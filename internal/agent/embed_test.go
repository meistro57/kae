package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meistro57/kae/internal/config"
	"github.com/meistro57/kae/internal/embeddings"
	"github.com/meistro57/kae/internal/graph"
	"github.com/meistro57/kae/internal/ingestion"
	"github.com/meistro57/kae/internal/llm"
	"github.com/meistro57/kae/internal/store"
)

// Failure-injection tests for issue #11: an embed phase must report what it
// actually achieved, retry transient write failures, verify persistence, and
// feed provenance only from verified chunks.

type stubProvider struct{ response string }

func (s stubProvider) Stream(system string, msgs []llm.Message) <-chan llm.Chunk {
	ch := make(chan llm.Chunk, 1)
	ch <- llm.Chunk{Type: llm.ChunkText, Text: s.response}
	close(ch)
	return ch
}

func (s stubProvider) ModelName() string { return "stub" }

// fakeQdrant emulates the chunk collection: writes are acknowledged only if the
// test allows them, and reads return whatever the test actually stored.
type fakeQdrant struct {
	mu         sync.Mutex
	stored     map[uint64]bool
	payloads   []map[string]any
	writeCalls int
	failWrites int  // fail this many write calls, starting with the second
	dropWrites bool // acknowledge writes without storing anything
}

func newFakeQdrant() *fakeQdrant {
	return &fakeQdrant{stored: make(map[uint64]bool)}
}

func (f *fakeQdrant) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()

		isChunkPoints := strings.HasPrefix(r.URL.Path, "/collections/"+store.CollectionChunks+"/points")
		switch {
		case isChunkPoints && r.Method == http.MethodPut:
			f.writeCalls++
			if f.writeCalls > 1 && f.writeCalls <= f.failWrites+1 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"status":"error","error":"injected write failure"}`))
				return
			}
			var payload struct {
				Points []struct {
					ID      any            `json:"id"`
					Payload map[string]any `json:"payload"`
				} `json:"points"`
			}
			body, _ := io.ReadAll(r.Body)
			dec := json.NewDecoder(bytes.NewReader(body))
			dec.UseNumber() // point IDs are uint64; float64 loses the low bits
			if err := dec.Decode(&payload); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !f.dropWrites {
				for _, p := range payload.Points {
					f.stored[toUint(p.ID)] = true
				}
			}
			for _, p := range payload.Points {
				f.payloads = append(f.payloads, p.Payload)
			}
			_, _ = w.Write([]byte(`{"status":"ok","result":{"status":"completed"}}`))

		case isChunkPoints && r.Method == http.MethodPost:
			var payload struct {
				IDs []uint64 `json:"ids"`
			}
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &payload)
			ids := make([]string, 0, len(payload.IDs))
			for _, id := range payload.IDs {
				if f.stored[id] {
					ids = append(ids, strconv.FormatUint(id, 10))
				}
			}
			_, _ = w.Write([]byte(`{"result":[` + idObjects(ids) + `]}`))

		default:
			_, _ = w.Write([]byte(`{"status":"ok","result":{"status":"completed"}}`))
		}
	}
}

func idObjects(ids []string) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = `{"id":` + id + `}`
	}
	return strings.Join(parts, ",")
}

func toUint(v any) uint64 {
	switch n := v.(type) {
	case float64:
		return uint64(n)
	case json.Number:
		u, _ := strconv.ParseUint(n.String(), 10, 64)
		return u
	}
	return 0
}

// fakeEmbeddings returns one valid vector per input and counts calls.
type fakeEmbeddings struct {
	mu      sync.Mutex
	dim     int
	calls   int
	batches []int
}

func (f *fakeEmbeddings) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++

		var payload struct {
			Input []string `json:"input"`
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.batches = append(f.batches, len(payload.Input))
		items := make([]string, len(payload.Input))
		for i := range payload.Input {
			vec := make([]float32, f.dim)
			vec[0] = float32(i + 1)
			vec[1] = 1
			encoded, _ := json.Marshal(vec)
			items[i] = fmt.Sprintf(`{"index":%d,"embedding":%s}`, i, encoded)
		}
		_, _ = w.Write([]byte(`{"data":[` + strings.Join(items, ",") + `]}`))
	}
}

func newTestEngine(t *testing.T, qdrantURL, embedURL string, dims int) *Engine {
	t.Helper()
	return &Engine{
		cfg:    &config.Config{CheckpointDir: t.TempDir()},
		graph:  graph.New(),
		fast:   stubProvider{response: `[{"domain":"Test Domain","confidence":0.9}]`},
		qdrant: store.NewClient(qdrantURL).WithRetryPolicy(2, time.Millisecond),
		embedder: embeddings.NewEmbedderWithConfig(embeddings.Config{
			APIKey:         "k",
			URL:            embedURL,
			Dimensions:     dims,
			MaxAttempts:    2,
			RetryBaseDelay: time.Millisecond,
			Timeout:        2 * time.Second,
		}),
		events: make(chan Event, 512),
		runID:  "run_test",
	}
}

func sourceChunks(n int) []ingestion.SourceChunk {
	texts := make([]string, n)
	for i := range texts {
		texts[i] = fmt.Sprintf("passage %d", i)
	}
	return ingestion.IdentifyChunks(texts, ingestion.SourceMeta{
		Source:      "https://example.org/source",
		NativeID:    "2401.00001",
		Version:     "v1",
		Coverage:    ingestion.CoverageAbstractOnly,
		ContentKind: ingestion.ContentAbstract,
		Extractor:   ingestion.ExtractorArxiv,
		Chunker:     ingestion.ChunkerWords200,
		RunTopic:    "test",
	})
}

func setup(t *testing.T) (*Engine, *fakeQdrant, *fakeEmbeddings) {
	t.Helper()
	verifyRetryDelay = time.Millisecond
	t.Cleanup(func() { verifyRetryDelay = 100 * time.Millisecond })

	fq := newFakeQdrant()
	qdrantSrv := httptest.NewServer(fq.handler())
	t.Cleanup(qdrantSrv.Close)

	fe := &fakeEmbeddings{dim: store.VectorDim}
	embedSrv := httptest.NewServer(fe.handler())
	t.Cleanup(embedSrv.Close)

	return newTestEngine(t, qdrantSrv.URL, embedSrv.URL, store.VectorDim), fq, fe
}

func TestEmbedPhaseVerifiesEveryChunk(t *testing.T) {
	eng, fq, _ := setup(t)

	stats := eng.embedPhase("test", sourceChunks(3))

	if stats.Status != EmbedStatusComplete {
		t.Fatalf("status = %q, want %q (%v)", stats.Status, EmbedStatusComplete, stats.Err)
	}
	if stats.Expected != 3 || stats.Written != 3 || stats.Verified != 3 || stats.Failed != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	fq.mu.Lock()
	stored := len(fq.stored)
	fq.mu.Unlock()
	if stored != 3 {
		t.Fatalf("qdrant stored %d points, want 3", stored)
	}
	if len(stats.VerifiedChunks) != 3 {
		t.Fatalf("VerifiedChunks = %d, want 3", len(stats.VerifiedChunks))
	}
	if len(stats.VerifiedPointIDs) != 3 {
		t.Fatalf("VerifiedPointIDs = %d, want 3", len(stats.VerifiedPointIDs))
	}

	// The ingested node is primary evidence and cites the stored points.
	var topic *graph.Node
	for _, n := range eng.graph.AllNodes() {
		if n.ID == slugify("test") {
			topic = n
		}
	}
	if topic == nil {
		t.Fatal("topic node not created")
	}
	if topic.Origin != "primary" {
		t.Fatalf("topic origin = %q, want primary", topic.Origin)
	}
	if len(topic.EvidenceIDs) != 3 {
		t.Fatalf("topic evidence = %v, want 3 point IDs", topic.EvidenceIDs)
	}
	for _, id := range topic.EvidenceIDs {
		if _, err := strconv.ParseUint(id, 10, 64); err != nil {
			t.Fatalf("evidence id %q is not a stored point ID", id)
		}
	}

	// Identity must reach the payload, not just the in-memory chunk.
	fq.mu.Lock()
	payloads := append([]map[string]any(nil), fq.payloads...)
	fq.mu.Unlock()
	if len(payloads) != 3 {
		t.Fatalf("captured %d payloads, want 3", len(payloads))
	}
	for _, pl := range payloads {
		if pl["source_id"] == nil || pl["evidence_id"] == nil || pl["chunk_id"] == nil {
			t.Fatalf("identity missing from payload: %v", pl)
		}
		if pl["locator"] == nil || pl["content_hash"] == nil || pl["extractor"] == nil || pl["chunker"] == nil {
			t.Fatalf("locator/revision missing from payload: %v", pl)
		}
		if pl["point_id"] == nil {
			t.Fatalf("point_id missing from payload: %v", pl)
		}
	}
}

func TestEmbedPhaseReportsPartialBatchFailure(t *testing.T) {
	eng, fq, _ := setup(t)
	// 25 chunks = batch of 20, then batch of 5. The first batch's write
	// succeeds; the second batch fails twice (original + one retry).
	fq.failWrites = 2

	stats := eng.embedPhase("test", sourceChunks(25))

	if stats.Status != EmbedStatusPartial {
		t.Fatalf("status = %q, want %q (%v)", stats.Status, EmbedStatusPartial, stats.Err)
	}
	if stats.Expected != 25 {
		t.Fatalf("Expected = %d, want 25", stats.Expected)
	}
	if stats.Verified != 20 {
		t.Fatalf("Verified = %d, want the first batch of 20", stats.Verified)
	}
	if stats.Failed != 5 {
		t.Fatalf("Failed = %d, want 5", stats.Failed)
	}
	if stats.Err == nil {
		t.Fatal("partial failure must carry an error")
	}
	if len(stats.VerifiedChunks) != 20 {
		t.Fatalf("VerifiedChunks = %d, want 20 (unverified chunks must not be provenance)",
			len(stats.VerifiedChunks))
	}
}

func TestEmbedPhaseFailsWhenReadbackIsNotVerified(t *testing.T) {
	eng, fq, _ := setup(t)
	fq.dropWrites = true // acknowledges every write, stores nothing

	stats := eng.embedPhase("test", sourceChunks(2))

	if stats.Status != EmbedStatusFailed {
		t.Fatalf("status = %q, want %q", stats.Status, EmbedStatusFailed)
	}
	if stats.Verified != 0 {
		t.Fatalf("Verified = %d, want 0", stats.Verified)
	}
	if stats.Err == nil || !strings.Contains(stats.Err.Error(), "not readable back") {
		t.Fatalf("expected unverified readback error, got %v", stats.Err)
	}
	if len(stats.VerifiedChunks) != 0 {
		t.Fatalf("VerifiedChunks = %d, want 0", len(stats.VerifiedChunks))
	}
}

func TestEmbedPhaseRefusesMismatchedEmbeddingSpace(t *testing.T) {
	fq := newFakeQdrant()
	qdrantSrv := httptest.NewServer(fq.handler())
	defer qdrantSrv.Close()
	fe := &fakeEmbeddings{dim: 3}
	embedSrv := httptest.NewServer(fe.handler())
	defer embedSrv.Close()

	eng := newTestEngine(t, qdrantSrv.URL, embedSrv.URL, 3)
	stats := eng.embedPhase("test", sourceChunks(1))

	if stats.Status != EmbedStatusFailed {
		t.Fatalf("status = %q, want failed", stats.Status)
	}
	if stats.Err == nil || !strings.Contains(stats.Err.Error(), "embedding space mismatch") {
		t.Fatalf("expected space mismatch error, got %v", stats.Err)
	}
	fq.mu.Lock()
	writes := fq.writeCalls
	fq.mu.Unlock()
	if writes != 0 {
		t.Fatalf("wrote %d batches into an incompatible collection, want 0", writes)
	}
	if fe.calls != 0 {
		t.Fatalf("embedded %d batches, want 0 before the dimension check", fe.calls)
	}
}

func TestEmbedPhaseResumesFromCheckpoint(t *testing.T) {
	eng, fq, _ := setup(t)
	fq.failWrites = 2 // first batch of 20 succeeds, second batch of 5 fails

	first := eng.embedPhase("test", sourceChunks(25))
	if first.Status != EmbedStatusPartial {
		t.Fatalf("setup run status = %q, want partial", first.Status)
	}

	// Same run and topic: the 20 verified chunks must be skipped, leaving only
	// the 5 that failed.
	fe := &fakeEmbeddings{dim: store.VectorDim}
	embedSrv := httptest.NewServer(fe.handler())
	defer embedSrv.Close()
	eng.embedder = embeddings.NewEmbedderWithConfig(embeddings.Config{
		APIKey: "k", URL: embedSrv.URL, Dimensions: store.VectorDim,
		MaxAttempts: 2, RetryBaseDelay: time.Millisecond, Timeout: 2 * time.Second,
	})

	cp := eng.loadEmbedCheckpoint("test")
	if len(cp.Verified) != 20 {
		t.Fatalf("checkpoint holds %d verified ids, want 20", len(cp.Verified))
	}

	second := eng.embedPhase("test", sourceChunks(25))
	if second.Status != EmbedStatusComplete {
		t.Fatalf("resumed status = %q, want complete (%v)", second.Status, second.Err)
	}
	if second.Verified != 25 {
		t.Fatalf("resumed Verified = %d, want 25", second.Verified)
	}
	// One batch of the 5 pending chunks, plus the topic-node embedding.
	if len(fe.batches) != 2 || fe.batches[0] != 5 {
		t.Fatalf("resume embedded batches %v, want [5 1] (only the pending chunks)", fe.batches)
	}
}

func TestEmbedCheckpointSkipsOtherRunAndTopic(t *testing.T) {
	dir := t.TempDir()
	eng := &Engine{cfg: &config.Config{CheckpointDir: dir}, runID: "run_1", events: make(chan Event, 8)}
	cp := newEmbedCheckpoint("run_1", "topic", eng.embedCheckpointPath("topic"))
	cp.add("id-a")
	if err := cp.save(); err != nil {
		t.Fatalf("save: %v", err)
	}

	got := eng.loadEmbedCheckpoint("topic")
	if !got.has("id-a") {
		t.Fatal("checkpoint should reload its own run/topic entries")
	}

	other := &Engine{cfg: &config.Config{CheckpointDir: dir}, runID: "run_2", events: make(chan Event, 8)}
	if other.loadEmbedCheckpoint("topic").has("id-a") {
		t.Fatal("checkpoint leaked across runs")
	}
	if eng.loadEmbedCheckpoint("another topic").has("id-a") {
		t.Fatal("checkpoint leaked across topics")
	}
}

func TestEmbedCheckpointIsWrittenAtomically(t *testing.T) {
	dir := t.TempDir()
	cp := newEmbedCheckpoint("run_1", "topic", filepath.Join(dir, "nested", "cp.json"))
	cp.add("a", "b")
	if err := cp.save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := os.Stat(cp.Path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file left behind after atomic save")
	}
	data, err := os.ReadFile(cp.Path)
	if err != nil {
		t.Fatalf("read checkpoint: %v", err)
	}
	var disk embedCheckpoint
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatalf("checkpoint is not valid JSON: %v", err)
	}
	if len(disk.Verified) != 2 {
		t.Fatalf("checkpoint holds %d ids, want 2", len(disk.Verified))
	}
}

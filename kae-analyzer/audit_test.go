package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Read-only audit tests (issue #13). The fake server serves collection config,
// count and scroll, and fails if the audit ever issues a write.

type auditFixture struct {
	count  int64
	points []map[string]any
	size   int
}

func (f auditFixture) server(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/collections/"):
			_, _ = fmt.Fprintf(w, `{"result":{"status":"green","points_count":%d,
				"created_at":"2026-10-26T21:21:30.987Z",
				"config":{"params":{"vectors":{"size":%d,"distance":"Cosine"}}}}}`, f.count, f.size)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/points/count"):
			_, _ = fmt.Fprintf(w, `{"result":{"count":%d}}`, f.count)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/points/scroll"):
			body, _ := json.Marshal(map[string]any{
				"result": map[string]any{"points": f.points},
			})
			_, _ = w.Write(body)
		default:
			t.Errorf("audit issued a non-read request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
}

func vec(n int, first float64) []any {
	v := make([]any, n)
	v[0] = first
	return v
}

func auditPoints(size int) []map[string]any {
	return []map[string]any{
		{
			"id":     1,
			"vector": vec(size, 1),
			"payload": map[string]any{
				"text": "A", "source": "s1", "run_id": "r1",
				"embedding_model": "test/model",
				"source_id":       "src_1", "evidence_id": "ev_1",
			},
		},
		{
			"id":     2,
			"vector": vec(size, 1),
			"payload": map[string]any{
				"text": "A", "source": "s1", "run_id": "r1",
				"source_id": "src_1", "evidence_id": "ev_1",
			},
		},
		{
			"id":     3,
			"vector": vec(size, 1),
			"payload": map[string]any{
				"text": "A", "source": "s1", "run_id": "r2",
				"source_id": "src_1", "evidence_id": "ev_1",
			},
		},
		{
			"id":     4,
			"vector": make([]any, size),
			"payload": map[string]any{
				"text": "B", "run_id": "", "lens_correction": true, "mystery": "x",
			},
		},
	}
}

func TestAuditMeasuresChunkCorpus(t *testing.T) {
	t.Setenv("EMBEDDINGS_DIM", "3")
	t.Setenv("EMBEDDINGS_MODEL", "test/model")
	size := 3

	fx := auditFixture{count: 4, points: auditPoints(size), size: size}
	srv := fx.server(t)
	defer srv.Close()

	old := qdrantURL
	qdrantURL = srv.URL
	defer func() { qdrantURL = old }()

	report, err := runAudit([]string{"kae_chunks"}, 100)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	if len(report.Collections) != 1 {
		t.Fatalf("got %d collections", len(report.Collections))
	}
	c := report.Collections[0]

	if c.Points != 4 || !c.ExactCount || !c.SampledAll {
		t.Fatalf("counts: points=%d exact=%v all=%v", c.Points, c.ExactCount, c.SampledAll)
	}
	if c.VectorSize != size || c.Distance != "Cosine" {
		t.Fatalf("config: size=%d distance=%q", c.VectorSize, c.Distance)
	}
	if c.VectorDims[size] != 4 {
		t.Fatalf("vector dims seen: %v", c.VectorDims)
	}
	if c.VectorZero != 1 {
		t.Fatalf("zero vectors = %d, want 1", c.VectorZero)
	}
	if c.UniqueSources != 1 {
		t.Fatalf("unique sources = %d, want 1", c.UniqueSources)
	}
	if c.MissingSource != 1 || c.MissingRunID != 1 {
		t.Fatalf("missing source=%d run_id=%d", c.MissingSource, c.MissingRunID)
	}
	if c.DuplicatePairs != 2 || c.DuplicateSameRun != 1 || c.DuplicateCrossRun != 1 {
		t.Fatalf("duplicates: total=%d same=%d cross=%d",
			c.DuplicatePairs, c.DuplicateSameRun, c.DuplicateCrossRun)
	}
	if c.MissingEvidenceID != 1 || c.MissingSourceID != 1 {
		t.Fatalf("identity coverage: missing evidence_id=%d source_id=%d",
			c.MissingEvidenceID, c.MissingSourceID)
	}
	if c.LensCorrections != 1 {
		t.Fatalf("lens corrections = %d", c.LensCorrections)
	}
	if c.UniqueRuns != 2 {
		t.Fatalf("unique runs = %d, want 2", c.UniqueRuns)
	}
	if len(c.UnknownKeys) != 1 || c.UnknownKeys[0] != "mystery" {
		t.Fatalf("unknown keys = %v", c.UnknownKeys)
	}
	if c.Producers["test/model"] != 1 {
		t.Fatalf("recorded producer = %v", c.Producers)
	}
	if c.Unrecorded != 3 {
		t.Fatalf("unrecorded = %d, want 3", c.Unrecorded)
	}
}

func TestAuditReportsUnknownProducerAndMismatch(t *testing.T) {
	t.Setenv("EMBEDDINGS_DIM", "1536")
	t.Setenv("EMBEDDINGS_MODEL", "openai/text-embedding-3-small")

	fx := auditFixture{count: 1, points: []map[string]any{{
		"id":      1,
		"vector":  vec(384, 1),
		"payload": map[string]any{"text": "A", "source": "s1", "run_id": "r1"},
	}}, size: 384}
	srv := fx.server(t)
	defer srv.Close()

	old := qdrantURL
	qdrantURL = srv.URL
	defer func() { qdrantURL = old }()

	report, err := runAudit([]string{"some_other_collection"}, 10)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	md := renderAuditMarkdown(report)

	if !strings.Contains(md, "mismatch") {
		t.Fatalf("markdown does not flag the dimension mismatch:\n%s", md)
	}
	if !strings.Contains(md, "unrecorded×1") {
		t.Fatalf("markdown does not report the unrecorded producer:\n%s", md)
	}
	if strings.Contains(md, "openai/text-embedding-3-small×") {
		t.Fatal("markdown invented a producer model from the collection name or dimensions")
	}
}

func TestAuditListsCollections(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/collections" {
			_, _ = io.WriteString(w, `{"result":{"collections":[{"name":"b"},{"name":"a"}]}}`)
			return
		}
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()

	old := qdrantURL
	qdrantURL = srv.URL
	defer func() { qdrantURL = old }()

	names, err := fetchCollectionNames()
	if err != nil {
		t.Fatalf("fetchCollectionNames: %v", err)
	}
	if len(names) != 2 || names[0] != "a" || names[1] != "b" {
		t.Fatalf("names = %v, want sorted [a b]", names)
	}
}

func TestAuditUnreachableServerIsReportedNotFatal(t *testing.T) {
	oldURL, oldClient := qdrantURL, auditHTTP
	qdrantURL = "http://127.0.0.1:1"
	// Keep the failure fast and independent of any configured proxy.
	auditHTTP = &http.Client{Timeout: 200 * time.Millisecond}
	defer func() { qdrantURL, auditHTTP = oldURL, oldClient }()

	report, err := runAudit([]string{"kae_chunks"}, 10)
	if err != nil {
		t.Fatalf("runAudit should record per-collection errors, got %v", err)
	}
	if len(report.Collections) != 1 || len(report.Collections[0].Errors) == 0 {
		t.Fatalf("expected a recorded collection error, got %+v", report.Collections)
	}
}

func TestAuditReconcilesSourceChunkCounts(t *testing.T) {
	fx := auditFixture{count: 2, size: 3, points: []map[string]any{
		{"id": 1, "vector": vec(3, 1), "payload": map[string]any{
			"text": "a", "source": "s1", "run_id": "r1",
			"source_id": "src_1", "evidence_id": "ev_1", "chunk_index": 0, "chunk_count": 3,
		}},
		{"id": 2, "vector": vec(3, 1), "payload": map[string]any{
			"text": "b", "source": "s1", "run_id": "r1",
			"source_id": "src_1", "evidence_id": "ev_2", "chunk_index": 1, "chunk_count": 3,
		}},
	}}
	srv := fx.server(t)
	defer srv.Close()

	old := qdrantURL
	qdrantURL = srv.URL
	defer func() { qdrantURL = old }()

	report, err := runAudit([]string{"kae_chunks"}, 100)
	if err != nil {
		t.Fatalf("runAudit: %v", err)
	}
	c := report.Collections[0]
	if c.ChunkCountSources != 1 || c.ChunkCountMismatch != 1 {
		t.Fatalf("chunk-count reconciliation: sources=%d mismatches=%d, want 1/1",
			c.ChunkCountSources, c.ChunkCountMismatch)
	}
}

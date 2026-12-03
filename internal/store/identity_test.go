package store

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// Issue #12: identity and locator fields must round-trip through the payload,
// and the recorded point_id must match the ID Qdrant actually stores.

func TestStoreChunkPersistsIdentity(t *testing.T) {
	var raw []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	chunk := &Chunk{
		ID:             "run_1_topic_3",
		Text:           "a passage",
		Source:         "https://example.org/paper",
		RunID:          "run_1",
		Vector:         unitVector(VectorDim),
		SourceID:       "src_abc",
		SourceNativeID: "2401.00001",
		SourceVersion:  "v2",
		Coverage:       "abstract_only",
		ContentKind:    "abstract",
		Rights:         "open-access",
		Locator:        "chunk 4/9",
		ChunkIndex:     3,
		ChunkCount:     9,
		ContentHash:    "hash",
		EvidenceID:     "ev_abc",
		Extractor:      "arxiv-atom-v1",
		Chunker:        "words-200-30-v1",
	}
	if err := NewClient(srv.URL).StoreChunk(chunk); err != nil {
		t.Fatalf("StoreChunk: %v", err)
	}

	// uint64 point IDs do not survive float64; decode with json.Number.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("decode upsert: %v", err)
	}
	points, _ := doc["points"].([]any)
	pt, _ := points[0].(map[string]any)
	payload, _ := pt["payload"].(map[string]any)

	want := map[string]any{
		"chunk_id":         "run_1_topic_3",
		"point_id":         json.Number(strconv.FormatUint(PointIDOf("run_1_topic_3"), 10)),
		"source_id":        "src_abc",
		"source_native_id": "2401.00001",
		"source_version":   "v2",
		"coverage":         "abstract_only",
		"content_kind":     "abstract",
		"rights":           "open-access",
		"locator":          "chunk 4/9",
		"chunk_index":      json.Number("3"),
		"chunk_count":      json.Number("9"),
		"content_hash":     "hash",
		"evidence_id":      "ev_abc",
		"extractor":        "arxiv-atom-v1",
		"chunker":          "words-200-30-v1",
	}
	for key, expected := range want {
		if payload[key] != expected {
			t.Fatalf("%s = %v, want %v", key, payload[key], expected)
		}
	}

	// The point ID in the payload must be the ID actually sent to Qdrant.
	wantID := strconv.FormatUint(PointIDOf("run_1_topic_3"), 10)
	if id, ok := pt["id"].(json.Number); !ok || id.String() != wantID {
		t.Fatalf("stored point id %v does not match PointIDOf %s", pt["id"], wantID)
	}
}

func TestStoreChunkOmitsUnknownIdentity(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	if err := NewClient(srv.URL).StoreChunk(&Chunk{
		ID: "x", Text: "t", Vector: unitVector(VectorDim),
	}); err != nil {
		t.Fatalf("StoreChunk: %v", err)
	}

	payload := firstPayload(t, got)
	for _, key := range []string{
		"source_id", "source_native_id", "source_version", "coverage",
		"content_kind", "rights", "locator", "content_hash", "evidence_id",
		"extractor", "chunker",
	} {
		if v, ok := payload[key]; ok {
			t.Fatalf("%s must be absent when unknown, got %v", key, v)
		}
	}
	// Occurrence identity is always known.
	if payload["chunk_id"] != "x" || payload["point_id"] == nil {
		t.Fatalf("occurrence identity missing: %v", payload)
	}
}

func TestSearchChunksReadsIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":[{"id":42,"score":0.9,"payload":{
			"text":"t",
			"chunk_id":"run_1_topic_0",
			"point_id":42,
			"source_id":"src_abc",
			"coverage":"full_text",
			"content_kind":"primary_text",
			"locator":"chunk 1/3",
			"chunk_index":0,
			"chunk_count":3,
			"evidence_id":"ev_abc",
			"source_version":"v2"
		}}]}`))
	}))
	defer srv.Close()

	chunks, err := NewClient(srv.URL).SearchChunks(unitVector(VectorDim), 1, nil)
	if err != nil {
		t.Fatalf("SearchChunks: %v", err)
	}
	c := chunks[0]
	if c.ChunkID != "run_1_topic_0" || c.PointID != 42 {
		t.Fatalf("occurrence identity = %q/%d", c.ChunkID, c.PointID)
	}
	if c.SourceID != "src_abc" || c.EvidenceID != "ev_abc" {
		t.Fatalf("evidence identity = %q/%q", c.SourceID, c.EvidenceID)
	}
	if c.Locator != "chunk 1/3" || c.ChunkIndex != 0 || c.ChunkCount != 3 {
		t.Fatalf("locator = %q %d/%d", c.Locator, c.ChunkIndex, c.ChunkCount)
	}
	if c.Coverage != "full_text" || c.ContentKind != "primary_text" {
		t.Fatalf("coverage/kind = %q/%q", c.Coverage, c.ContentKind)
	}
}

func TestStoreNodePersistsEvidence(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	err := NewClient(srv.URL).StoreNode(&NodeRecord{
		ID:          "run_1_topic",
		Label:       "topic",
		RunID:       "run_1",
		Vector:      unitVector(VectorDim),
		Origin:      "primary",
		EvidenceIDs: []string{"11", "22"},
	})
	if err != nil {
		t.Fatalf("StoreNode: %v", err)
	}

	payload := firstPayload(t, got)
	if payload["origin"] != "primary" {
		t.Fatalf("origin = %v", payload["origin"])
	}
	ids, _ := payload["evidence_ids"].([]any)
	if len(ids) != 2 || ids[0] != "11" || ids[1] != "22" {
		t.Fatalf("evidence_ids = %v", payload["evidence_ids"])
	}
}

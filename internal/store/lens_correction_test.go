package store

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestStoreChunkPreservesLensCorrection is a regression test for issue #7,
// item "Generated-correction provenance".
//
// kae-lens writes correction chunks into kae_chunks with lens_correction=true
// (kae-lens/internal/lens/writer.go). store.Chunk carries the chunk into the
// collection, and store.SearchChunks reads it back out. If neither carries the
// flag, a caller cannot distinguish an AI-generated correction from a primary
// source passage — which is exactly the provenance loss the issue describes.
//
// This test fails on 040af41 because Chunk has no LensCorrection field.
func TestStoreChunkPreservesLensCorrection(t *testing.T) {
	var got map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		// Qdrant upsert shape: {"points":[{ "payload": {...} }, ...]}
		got = payload
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	if err := c.StoreChunk(&Chunk{
		ID:             "correction-1",
		Text:           "lens correction text",
		Source:         "kae-lens",
		LensCorrection: true,
		Vector:         unitVector(VectorDim),
	}); err != nil {
		t.Fatalf("StoreChunk: %v", err)
	}

	points, _ := got["points"].([]any)
	if len(points) == 0 {
		t.Fatalf("no points in upsert payload: %v", got)
	}
	pt, _ := points[0].(map[string]any)
	pl, _ := pt["payload"].(map[string]any)

	v, ok := pl["lens_correction"]
	if !ok {
		t.Fatalf("lens_correction absent from stored payload; keys=%v", keysOf(pl))
	}
	if b, _ := v.(bool); !b {
		t.Fatalf("lens_correction stored as %v, want true", v)
	}
}

// TestSearchChunksReadsLensCorrection is the read half of the same defect.
// A correction chunk that survives storage is useless if retrieval silently
// drops the flag back to the zero value.
func TestSearchChunksReadsLensCorrection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":[
			{"id":"a","score":0.9,"payload":{"text":"correction","lens_correction":true}},
			{"id":"b","score":0.8,"payload":{"text":"primary source"}}
		]}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	chunks, err := c.SearchChunks(unitVector(VectorDim), 2, nil)
	if err != nil {
		t.Fatalf("SearchChunks: %v", err)
	}
	if len(chunks) != 2 {
		t.Fatalf("got %d chunks, want 2", len(chunks))
	}
	if !chunks[0].LensCorrection {
		t.Fatalf("chunk a: LensCorrection=false, want true (flag dropped on read)")
	}
	if chunks[1].LensCorrection {
		t.Fatalf("chunk b: LensCorrection=true, want false (flag invented on read)")
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// unitVector builds a valid embedding for the collection's dimension so store
// validation (issue #11) does not reject provenance-only test payloads.
func unitVector(dim int) []float32 {
	v := make([]float32, dim)
	v[0] = 1
	return v
}

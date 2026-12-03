package store

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Issue #13: a vector should carry the manifest of the space that produced it,
// so a reader does not have to infer the model from the dimensions.
func TestStoreChunkPersistsEmbeddingManifest(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	err := NewClient(srv.URL).StoreChunk(&Chunk{
		ID:             "chunk-1",
		Text:           "text",
		Source:         "source",
		Vector:         unitVector(VectorDim),
		EmbeddingModel: "openai/text-embedding-3-small",
		EmbeddingDims:  VectorDim,
		EmbeddingSpace: "openai/text-embedding-3-small:1536:Cosine:v1",
	})
	if err != nil {
		t.Fatalf("StoreChunk: %v", err)
	}

	payload := firstPayload(t, got)
	if payload["embedding_model"] != "openai/text-embedding-3-small" {
		t.Fatalf("embedding_model = %v", payload["embedding_model"])
	}
	if dims, _ := payload["embedding_dims"].(float64); int(dims) != VectorDim {
		t.Fatalf("embedding_dims = %v", payload["embedding_dims"])
	}
	if payload["embedding_space"] != "openai/text-embedding-3-small:1536:Cosine:v1" {
		t.Fatalf("embedding_space = %v", payload["embedding_space"])
	}
}

// An unknown manifest must be recorded as absent, not invented. Older records
// have no producer model and the audit has to be able to say so.
func TestStoreChunkOmitsUnknownManifest(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	if err := NewClient(srv.URL).StoreChunk(&Chunk{
		ID:     "chunk-1",
		Text:   "text",
		Vector: unitVector(VectorDim),
	}); err != nil {
		t.Fatalf("StoreChunk: %v", err)
	}

	payload := firstPayload(t, got)
	for _, key := range []string{"embedding_model", "embedding_dims", "embedding_space"} {
		if _, ok := payload[key]; ok {
			t.Fatalf("%s must be absent when unknown, got %v", key, payload[key])
		}
	}
}

func TestSearchChunksReadsEmbeddingManifest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"result":[
			{"id":"a","score":0.9,"payload":{
				"text":"t",
				"embedding_model":"openai/text-embedding-3-small",
				"embedding_dims":%d,
				"embedding_space":"openai/text-embedding-3-small:%d:Cosine:v1"
			}}
		]}`, VectorDim, VectorDim)
	}))
	defer srv.Close()

	chunks, err := NewClient(srv.URL).SearchChunks(unitVector(VectorDim), 1, nil)
	if err != nil {
		t.Fatalf("SearchChunks: %v", err)
	}
	if len(chunks) != 1 {
		t.Fatalf("got %d chunks", len(chunks))
	}
	if chunks[0].EmbeddingModel != "openai/text-embedding-3-small" {
		t.Fatalf("model = %q", chunks[0].EmbeddingModel)
	}
	if chunks[0].EmbeddingDims != VectorDim {
		t.Fatalf("dims = %d", chunks[0].EmbeddingDims)
	}
	if chunks[0].EmbeddingSpace == "" {
		t.Fatal("embedding_space was dropped on read")
	}
}

func firstPayload(t *testing.T, upsert map[string]any) map[string]any {
	t.Helper()
	points, _ := upsert["points"].([]any)
	if len(points) == 0 {
		t.Fatalf("no points in upsert payload: %v", upsert)
	}
	pt, _ := points[0].(map[string]any)
	payload, _ := pt["payload"].(map[string]any)
	if payload == nil {
		t.Fatalf("no payload in point: %v", pt)
	}
	return payload
}

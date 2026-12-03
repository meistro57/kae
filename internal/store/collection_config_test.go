package store

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Issue #13: a collection that exists (HTTP 200) was accepted without checking
// its vector configuration, so KAE would happily write 1536-dim vectors into a
// 384-dim collection. ensureCollection now verifies size and distance.

func collectionServer(t *testing.T, body string, status int) (*httptest.Server, *map[string]any) {
	t.Helper()
	var created map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &created)
			_, _ = w.Write([]byte(`{"result":true}`))
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	return srv, &created
}

func TestEnsureCollectionAcceptsMatchingSpace(t *testing.T) {
	srv, created := collectionServer(t, fmt.Sprintf(`{"result":{"config":{"params":{"vectors":{"size":%d,"distance":"Cosine"}}}}}`, VectorDim), 200)
	defer srv.Close()

	if err := NewClient(srv.URL).ensureCollection(CollectionChunks); err != nil {
		t.Fatalf("ensureCollection: %v", err)
	}
	if *created != nil {
		t.Fatalf("existing collection must not be recreated: %v", *created)
	}
}

func TestEnsureCollectionAcceptsSingleNamedVector(t *testing.T) {
	srv, _ := collectionServer(t, fmt.Sprintf(`{"result":{"config":{"params":{"vectors":{"text":{"size":%d,"distance":"Cosine"}}}}}}`, VectorDim), 200)
	defer srv.Close()

	if err := NewClient(srv.URL).ensureCollection(CollectionChunks); err != nil {
		t.Fatalf("ensureCollection: %v", err)
	}
}

func TestEnsureCollectionRejectsWrongDimension(t *testing.T) {
	srv, _ := collectionServer(t, `{"result":{"config":{"params":{"vectors":{"size":384,"distance":"Cosine"}}}}}`, 200)
	defer srv.Close()

	err := NewClient(srv.URL).ensureCollection(CollectionChunks)
	if err == nil {
		t.Fatal("expected dimension mismatch error, got nil")
	}
	if !strings.Contains(err.Error(), "vector size 384") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEnsureCollectionRejectsWrongDistance(t *testing.T) {
	srv, _ := collectionServer(t, fmt.Sprintf(`{"result":{"config":{"params":{"vectors":{"size":%d,"distance":"Euclid"}}}}}`, VectorDim), 200)
	defer srv.Close()

	err := NewClient(srv.URL).ensureCollection(CollectionChunks)
	if err == nil {
		t.Fatal("expected distance mismatch error, got nil")
	}
	if !strings.Contains(err.Error(), "Euclid") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEnsureCollectionRejectsMultipleVectorSpaces(t *testing.T) {
	srv, _ := collectionServer(t, fmt.Sprintf(`{"result":{"config":{"params":{"vectors":{
		"text":{"size":%d,"distance":"Cosine"},
		"image":{"size":512,"distance":"Cosine"}}}}}}`, VectorDim), 200)
	defer srv.Close()

	err := NewClient(srv.URL).ensureCollection(CollectionChunks)
	if err == nil {
		t.Fatal("expected error for multiple vector spaces, got nil")
	}
	if !strings.Contains(err.Error(), "2 vector spaces") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEnsureCollectionCreatesMissingCollection(t *testing.T) {
	srv, created := collectionServer(t, `{"status":{"error":"Not found"}}`, http.StatusNotFound)
	defer srv.Close()

	if err := NewClient(srv.URL).ensureCollection(CollectionChunks); err != nil {
		t.Fatalf("ensureCollection: %v", err)
	}
	vectors, _ := (*created)["vectors"].(map[string]any)
	if vectors == nil {
		t.Fatalf("collection creation body missing vectors: %v", *created)
	}
	if size, _ := vectors["size"].(float64); int(size) != VectorDim {
		t.Fatalf("created with size %v, want %d", vectors["size"], VectorDim)
	}
	if dist, _ := vectors["distance"].(string); !strings.EqualFold(dist, "Cosine") {
		t.Fatalf("created with distance %v, want Cosine", vectors["distance"])
	}
}

func TestEnsureCollectionPropagatesUnreachableServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"status":"boom"}`))
	}))
	defer srv.Close()

	err := NewClient(srv.URL).ensureCollection(CollectionChunks)
	if err == nil {
		t.Fatal("expected error when collection lookup fails with 500, got nil")
	}
}

func TestSearchChunksRefusesMismatchedQuerySpace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server must not receive a query from another embedding space")
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL).SearchChunks([]float32{1, 0, 0}, 5, nil)
	if err == nil {
		t.Fatal("expected mismatch error, got nil")
	}
	if !strings.Contains(err.Error(), "refusing to compare across embedding spaces") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFindSimilarNodesRefusesMismatchedQuerySpace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server must not receive a query from another embedding space")
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL).FindSimilarNodes([]float32{1, 0, 0}, 5, "")
	if err == nil {
		t.Fatal("expected mismatch error, got nil")
	}
	if !strings.Contains(err.Error(), "refusing to compare across embedding spaces") {
		t.Fatalf("unexpected error: %v", err)
	}
}

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Retrieval must refuse a collection built for another embedding space. Cosine
// similarity is only meaningful inside one space; the engine already rejects
// incompatible collections, and the analyzer must not compare across them.
func TestEnsureCollectionMatchesSpaceRejectsMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"result":{"status":"green","config":{"params":{"vectors":{"size":768,"distance":"Cosine"}}}}}`)
	}))
	defer srv.Close()

	old := qdrantURL
	qdrantURL = srv.URL
	defer func() { qdrantURL = old }()

	space := embedSpace{Model: "google/gemini-embedding-2", Dimensions: 3072}
	err := ensureCollectionMatchesSpace("kae_chunks", space)
	if err == nil || !strings.Contains(err.Error(), "refusing to compare different spaces") {
		t.Fatalf("expected a space mismatch error, got %v", err)
	}
}

func TestEnsureCollectionMatchesSpaceRejectsNonCosine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"result":{"status":"green","config":{"params":{"vectors":{"size":3072,"distance":"Dot"}}}}}`)
	}))
	defer srv.Close()

	old := qdrantURL
	qdrantURL = srv.URL
	defer func() { qdrantURL = old }()

	space := embedSpace{Model: "google/gemini-embedding-2", Dimensions: 3072}
	if err := ensureCollectionMatchesSpace("kae_chunks", space); err == nil {
		t.Fatal("expected a distance mismatch error")
	}
}

func TestEnsureCollectionMatchesSpaceAcceptsMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"result":{"status":"green","config":{"params":{"vectors":{"size":3072,"distance":"Cosine"}}}}}`)
	}))
	defer srv.Close()

	old := qdrantURL
	qdrantURL = srv.URL
	defer func() { qdrantURL = old }()

	space := embedSpace{Model: "google/gemini-embedding-2", Dimensions: 3072}
	if err := ensureCollectionMatchesSpace("kae_chunks", space); err != nil {
		t.Fatalf("matching space was rejected: %v", err)
	}
}

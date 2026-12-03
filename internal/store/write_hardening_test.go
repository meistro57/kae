package store

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Failure-injection tests for issue #11: a write is only reported as successful
// when Qdrant acknowledges it as completed, transient failures are retried, and
// malformed vectors never leave the process.

func testClient(url string) *Client {
	return NewClient(url).WithRetryPolicy(3, time.Millisecond)
}

func batch(n int) []*Chunk {
	chunks := make([]*Chunk, n)
	for i := range chunks {
		chunks[i] = &Chunk{
			ID:     "chunk-" + string(rune('a'+i)),
			Text:   "text",
			Source: "source",
			Vector: unitVector(VectorDim),
		}
	}
	return chunks
}

func TestStoreChunksWaitsForCompletion(t *testing.T) {
	var waited bool
	var points []any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		waited = r.URL.Query().Get("wait") == "true"
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		points, _ = payload["points"].([]any)
		_, _ = w.Write([]byte(`{"status":"ok","result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	if err := testClient(srv.URL).StoreChunks(batch(2)); err != nil {
		t.Fatalf("StoreChunks: %v", err)
	}
	if !waited {
		t.Fatal("upsert did not request wait=true; completion cannot be confirmed")
	}
	if len(points) != 2 {
		t.Fatalf("expected 2 points in one batch, got %d", len(points))
	}
}

func TestStoreChunksRejectsNonCompletedAcknowledgement(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":{"status":"acknowledged"}}`))
	}))
	defer srv.Close()

	err := testClient(srv.URL).StoreChunks(batch(1))
	if err == nil {
		t.Fatal("expected error for acknowledged-but-not-completed write, got nil")
	}
	if !strings.Contains(err.Error(), "not completed") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestStoreChunksRetriesTransientFailure(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"unavailable"}`))
			return
		}
		_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	if err := testClient(srv.URL).StoreChunks(batch(1)); err != nil {
		t.Fatalf("StoreChunks should recover from 503: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("expected 3 attempts (2 failures + success), got %d", got)
	}
}

func TestStoreChunksFailsAfterBoundedAttempts(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"status":"boom"}`))
	}))
	defer srv.Close()

	err := testClient(srv.URL).StoreChunks(batch(1))
	if err == nil {
		t.Fatal("expected error after exhausting retries, got nil")
	}
	if !strings.Contains(err.Error(), "after 3 attempts") {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("expected 3 bounded attempts, got %d", got)
	}
}

func TestStoreChunksDoesNotRetryClientError(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":"bad"}`))
	}))
	defer srv.Close()

	err := testClient(srv.URL).StoreChunks(batch(1))
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("expected 400 error, got %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("4xx must not be retried; got %d requests", got)
	}
}

func TestStoreChunksRetryKeepsBatchIntact(t *testing.T) {
	var lastSize int
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			Points []any `json:"points"`
		}
		_ = json.Unmarshal(body, &payload)
		lastSize = len(payload.Points)
		if n == 1 {
			// Fail mid-batch: the client must retry the whole batch, not the
			// remaining tail, so the server sees the same set twice.
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
	}))
	defer srv.Close()

	if err := testClient(srv.URL).StoreChunks(batch(3)); err != nil {
		t.Fatalf("StoreChunks: %v", err)
	}
	if lastSize != 3 {
		t.Fatalf("retry sent %d points, want the full batch of 3", lastSize)
	}
}

func TestStoreChunksValidatesBeforeWriting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server must not be called for an invalid vector")
	}))
	defer srv.Close()

	zero := make([]float32, VectorDim)
	nan := unitVector(VectorDim)
	nan[3] = float32(math.NaN())

	cases := map[string][]float32{
		"nil":        nil,
		"short":      {1, 2, 3},
		"zero":       zero,
		"non-finite": nan,
	}
	for name, vec := range cases {
		t.Run(name, func(t *testing.T) {
			err := testClient(srv.URL).StoreChunks([]*Chunk{{ID: "x", Vector: vec}})
			if err == nil {
				t.Fatalf("expected validation error for %s vector, got nil", name)
			}
		})
	}
}

func TestStoreChunksEmptyBatchIsNoop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server must not be called for an empty batch")
	}))
	defer srv.Close()

	if err := testClient(srv.URL).StoreChunks(nil); err != nil {
		t.Fatalf("StoreChunks(nil): %v", err)
	}
}

func TestVerifyChunksReportsPersistedAndMissing(t *testing.T) {
	present := pointID("chunk-a")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			IDs []uint64 `json:"ids"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Errorf("retrieve body: %v", err)
		}
		if len(payload.IDs) != 2 {
			t.Errorf("expected 2 ids in retrieve request, got %d", len(payload.IDs))
		}
		_, _ = w.Write([]byte(`{"result":[{"id":` + itoa(present) + `}]}`))
	}))
	defer srv.Close()

	found, err := testClient(srv.URL).VerifyChunks([]string{"chunk-a", "chunk-b"})
	if err != nil {
		t.Fatalf("VerifyChunks: %v", err)
	}
	if !found["chunk-a"] {
		t.Fatal("chunk-a should be reported as persisted")
	}
	if found["chunk-b"] {
		t.Fatal("chunk-b should be reported as missing")
	}
}

func TestVerifyChunksEmptyIsNoop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server must not be called with no ids")
	}))
	defer srv.Close()

	found, err := testClient(srv.URL).VerifyChunks(nil)
	if err != nil || len(found) != 0 {
		t.Fatalf("expected empty map, got (%v, %v)", found, err)
	}
}

func itoa(u uint64) string {
	const digits = "0123456789"
	if u == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for u > 0 {
		i--
		buf[i] = digits[u%10]
		u /= 10
	}
	return string(buf[i:])
}

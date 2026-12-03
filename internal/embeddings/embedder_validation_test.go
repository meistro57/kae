package embeddings

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Failure-injection tests for issue #11: embedding responses are validated
// before they reach storage. The old client returned vectors in response order
// with no count, index, dimension or finiteness checks.

func testEmbedder(url string) *Embedder {
	return NewEmbedderWithConfig(Config{
		APIKey:         "test-key",
		URL:            url,
		Model:          "test/model",
		Dimensions:     8,
		MaxAttempts:    3,
		RetryBaseDelay: time.Millisecond,
		Timeout:        2 * time.Second,
	})
}

func vecJSON(vals ...float32) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = fmt.Sprintf("%g", v)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func itemJSON(index int, vals ...float32) string {
	return fmt.Sprintf(`{"index":%d,"embedding":%s}`, index, vecJSON(vals...))
}

func responseJSON(items ...string) string {
	return `{"data":[` + strings.Join(items, ",") + `]}`
}

func eight(x float32) []float32 {
	v := make([]float32, 8)
	v[0] = x
	v[1] = 1
	return v
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func TestEmbedBatchHonoursResponseIndex(t *testing.T) {
	// Server returns the two vectors out of order. The old client would have
	// silently paired text 0 with the second vector.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, responseJSON(
			itemJSON(1, eight(2)...),
			itemJSON(0, eight(1)...),
		))
	}))
	defer srv.Close()

	vecs, err := testEmbedder(srv.URL).EmbedBatch([]string{"a", "b"})
	if err != nil {
		t.Fatalf("EmbedBatch: %v", err)
	}
	if len(vecs) != 2 {
		t.Fatalf("got %d vectors, want 2", len(vecs))
	}
	if vecs[0][0] != 1 || vecs[1][0] != 2 {
		t.Fatalf("vectors not reordered by index: got first components %v and %v",
			vecs[0][0], vecs[1][0])
	}
}

func TestEmbedBatchRejectsShortResponse(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		writeJSON(w, 200, responseJSON(itemJSON(0, eight(1)...)))
	}))
	defer srv.Close()

	_, err := testEmbedder(srv.URL).EmbedBatch([]string{"a", "b"})
	if err == nil {
		t.Fatal("expected error for 1 vector / 2 inputs, got nil")
	}
	if !strings.Contains(err.Error(), "1 vectors for 2 inputs") {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("expected 3 attempts for a retryable short response, got %d", got)
	}
}

func TestEmbedBatchRejectsDuplicateAndMissingIndices(t *testing.T) {
	cases := map[string]struct {
		inputs int
		body   string
		want   string
	}{
		"duplicate": {
			inputs: 2,
			body:   responseJSON(itemJSON(0, eight(1)...), itemJSON(0, eight(2)...)),
			want:   "repeats index 0",
		},
		"short": {
			inputs: 3,
			body:   responseJSON(itemJSON(0, eight(1)...), itemJSON(2, eight(2)...)),
			want:   "2 vectors for 3 inputs",
		},
		"out of range": {
			inputs: 2,
			body:   responseJSON(itemJSON(0, eight(1)...), itemJSON(7, eight(2)...)),
			want:   "out of range",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, 200, tc.body)
			}))
			defer srv.Close()

			texts := make([]string, tc.inputs)
			_, err := testEmbedder(srv.URL).EmbedBatch(texts)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestEmbedBatchRejectsWrongDimensionWithoutRetry(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		writeJSON(w, 200, responseJSON(itemJSON(0, 1, 2, 3)))
	}))
	defer srv.Close()

	_, err := testEmbedder(srv.URL).EmbedBatch([]string{"a"})
	if err == nil {
		t.Fatal("expected dimension mismatch error, got nil")
	}
	if !strings.Contains(err.Error(), "dimension mismatch") {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("dimension mismatch should not be retried; got %d requests", got)
	}
}

func TestEmbedBatchRejectsZeroVector(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, responseJSON(itemJSON(0, make([]float32, 8)...)))
	}))
	defer srv.Close()

	_, err := testEmbedder(srv.URL).EmbedBatch([]string{"a"})
	if err == nil || !strings.Contains(err.Error(), "all-zero") {
		t.Fatalf("expected all-zero vector rejection, got %v", err)
	}
}

func TestValidateVectorRejectsNonFinite(t *testing.T) {
	cases := map[string][]float32{
		"nan": {1, float32(math.NaN())},
		"inf": {1, float32(math.Inf(1))},
	}
	for name, v := range cases {
		t.Run(name, func(t *testing.T) {
			if err := validateVector(v); err == nil {
				t.Fatalf("expected non-finite vector to be rejected, got nil")
			}
		})
	}
}

func TestEmbedBatchRetriesTransientFailure(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			writeJSON(w, 503, `{"error":"upstream unavailable"}`)
			return
		}
		writeJSON(w, 200, responseJSON(itemJSON(0, eight(1)...)))
	}))
	defer srv.Close()

	vecs, err := testEmbedder(srv.URL).EmbedBatch([]string{"a"})
	if err != nil {
		t.Fatalf("EmbedBatch should recover from 503: %v", err)
	}
	if len(vecs) != 1 {
		t.Fatalf("got %d vectors, want 1", len(vecs))
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("expected 3 requests (2 failures + success), got %d", got)
	}
}

func TestEmbedBatchDoesNotRetryClientError(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		writeJSON(w, 400, `{"error":"bad request"}`)
	}))
	defer srv.Close()

	_, err := testEmbedder(srv.URL).EmbedBatch([]string{"a"})
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("expected 400 error, got %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("4xx must not be retried; got %d requests", got)
	}
}

func TestEmbedBatchFailsAfterBoundedAttempts(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		writeJSON(w, 500, `{"error":"boom"}`)
	}))
	defer srv.Close()

	_, err := testEmbedder(srv.URL).EmbedBatch([]string{"a"})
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

func TestEmbedBatchEmptyInputMakesNoRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("server should not be called for empty input")
	}))
	defer srv.Close()

	vecs, err := testEmbedder(srv.URL).EmbedBatch(nil)
	if err != nil || vecs != nil {
		t.Fatalf("expected (nil, nil), got (%v, %v)", vecs, err)
	}
}

func TestEmbedderDefaultsDescribeEmbeddingSpace(t *testing.T) {
	e := NewEmbedder("key")
	if e.Model() != DefaultModel {
		t.Fatalf("model = %q, want %q", e.Model(), DefaultModel)
	}
	if e.Dimensions() != DefaultDim {
		t.Fatalf("dimensions = %d, want %d", e.Dimensions(), DefaultDim)
	}
}

func TestEmbedBatchSendsConfiguredDimensions(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		writeJSON(w, 200, responseJSON(itemJSON(0, eight(1)...)))
	}))
	defer srv.Close()

	if _, err := testEmbedder(srv.URL).EmbedBatch([]string{"a"}); err != nil {
		t.Fatalf("EmbedBatch: %v", err)
	}
	if dims, _ := got["dimensions"].(float64); int(dims) != 8 {
		t.Fatalf("request dimensions = %v, want 8", got["dimensions"])
	}
	if got["model"] != "test/model" {
		t.Fatalf("request model = %v", got["model"])
	}
}

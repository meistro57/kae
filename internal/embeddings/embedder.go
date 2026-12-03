package embeddings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"
)

const (
	// DefaultModel is the embedding model KAE writes with. It is an OpenRouter
	// model id. Gemini Embedding 2 is multimodal and 3072-dim at full quality.
	DefaultModel = "google/gemini-embedding-2"
	// DefaultDim is the vector size of DefaultModel.
	DefaultDim = 3072
	// DefaultURL is the OpenRouter-compatible embeddings endpoint.
	DefaultURL = "https://openrouter.ai/api/v1/embeddings"

	// DefaultRequestTimeout bounds a single embed request.
	DefaultRequestTimeout = 60 * time.Second
	// DefaultMaxAttempts bounds retries for transient embed failures.
	DefaultMaxAttempts = 3
	// DefaultRetryBaseDelay is the first backoff delay; later attempts double it.
	DefaultRetryBaseDelay = 250 * time.Millisecond

	// maxResponseBytes caps how much of an embed response we read.
	maxResponseBytes = 32 << 20
)

// Config describes the embedding space a client talks to. Zero values fall back
// to the package defaults (DefaultModel/DefaultDim/DefaultURL).
type Config struct {
	APIKey string
	URL    string
	Model  string

	// Dimensions is the expected vector size. A response whose vectors have a
	// different length is rejected instead of being written into a collection
	// that assumes another embedding space.
	Dimensions int

	MaxAttempts    int
	RetryBaseDelay time.Duration
	Timeout        time.Duration

	// HTTPClient overrides the default client (used by tests).
	HTTPClient *http.Client
}

// Embedder converts text to float32 vectors via an OpenAI-compatible endpoint.
type Embedder struct {
	apiKey         string
	url            string
	model          string
	dim            int
	maxAttempts    int
	retryBaseDelay time.Duration
	timeout        time.Duration
	http           *http.Client
}

// NewEmbedder keeps the historical constructor: OpenRouter key, default model.
func NewEmbedder(apiKey string) *Embedder {
	return NewEmbedderWithConfig(Config{APIKey: apiKey})
}

// NewEmbedderWithConfig builds an Embedder from an explicit embedding-space
// configuration. Missing fields fall back to defaults so an unset environment
// keeps behaving exactly like the old hardcoded client.
func NewEmbedderWithConfig(cfg Config) *Embedder {
	if cfg.URL == "" {
		cfg.URL = DefaultURL
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.Dimensions <= 0 {
		cfg.Dimensions = DefaultDim
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = DefaultMaxAttempts
	}
	if cfg.RetryBaseDelay <= 0 {
		cfg.RetryBaseDelay = DefaultRetryBaseDelay
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultRequestTimeout
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: cfg.Timeout}
	}
	return &Embedder{
		apiKey:         cfg.APIKey,
		url:            cfg.URL,
		model:          cfg.Model,
		dim:            cfg.Dimensions,
		maxAttempts:    cfg.MaxAttempts,
		retryBaseDelay: cfg.RetryBaseDelay,
		timeout:        cfg.Timeout,
		http:           cfg.HTTPClient,
	}
}

// Model reports the embedding model this client requests.
func (e *Embedder) Model() string { return e.model }

// Dimensions reports the vector size this client expects.
func (e *Embedder) Dimensions() int { return e.dim }

// Embed returns a vector for a single string.
func (e *Embedder) Embed(text string) ([]float32, error) {
	vecs, err := e.EmbedBatch([]string{text})
	if err != nil {
		return nil, err
	}
	if len(vecs) == 0 {
		return nil, fmt.Errorf("no embeddings returned")
	}
	return vecs[0], nil
}

// EmbedBatch embeds multiple strings in one API call. Vectors are returned in
// input order; the response's per-item index is honoured rather than assumed.
// Transient failures (network, 429, 5xx, truncated responses) are retried with
// bounded backoff. A response that does not match the request is rejected.
func (e *Embedder) EmbedBatch(texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	var lastErr error
	for attempt := 0; attempt < e.maxAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(e.retryBaseDelay << (attempt - 1))
		}
		vecs, retryable, err := e.embedOnce(texts)
		if err == nil {
			return vecs, nil
		}
		lastErr = err
		if !retryable {
			return nil, err
		}
	}
	return nil, fmt.Errorf("embed batch failed after %d attempts: %w", e.maxAttempts, lastErr)
}

func (e *Embedder) embedOnce(texts []string) ([][]float32, bool, error) {
	payload := map[string]any{
		"model": e.model,
		"input": texts,
	}
	// Ask for the configured size explicitly. Gemini Embedding 2 supports
	// 3072/1536/768; sending it avoids depending on a provider default.
	if e.dim > 0 {
		payload["dimensions"] = e.dim
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, false, fmt.Errorf("embed marshal: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), e.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.url, bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Authorization", "Bearer "+e.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.http.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("embed request: %w", err)
	}
	defer resp.Body.Close()

	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, true, fmt.Errorf("embed read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, retryable, fmt.Errorf("embed API %d: %s", resp.StatusCode, truncate(string(b), 512))
	}

	var result struct {
		Data []embeddingItem `json:"data"`
	}
	if err := json.Unmarshal(b, &result); err != nil {
		// A truncated or partially written body is worth another attempt.
		return nil, true, fmt.Errorf("embed unmarshal: %w", err)
	}

	vecs, err := validateEmbeddingResponse(len(texts), result.Data, e.dim)
	if err != nil {
		_, shape := err.(*responseShapeError)
		return nil, shape, err
	}
	return vecs, false, nil
}

// responseShapeError marks a response whose count/index structure does not match
// the request. These are retried because they usually mean a truncated body.
type responseShapeError struct{ msg string }

func (e *responseShapeError) Error() string { return e.msg }

type embeddingItem struct {
	Index     int       `json:"index"`
	Embedding []float32 `json:"embedding"`
}

// validateEmbeddingResponse enforces the invariants downstream writers assume:
// exactly one vector per input, indices forming a permutation of 0..n-1,
// consistent dimensions, finite components, and a non-zero vector.
func validateEmbeddingResponse(n int, data []embeddingItem, dim int) ([][]float32, error) {
	if len(data) != n {
		return nil, &responseShapeError{
			msg: fmt.Sprintf("embedding response returned %d vectors for %d inputs", len(data), n),
		}
	}

	out := make([][]float32, n)
	seen := make([]bool, n)
	for _, d := range data {
		if d.Index < 0 || d.Index >= n {
			return nil, &responseShapeError{
				msg: fmt.Sprintf("embedding response index %d out of range for %d inputs", d.Index, n),
			}
		}
		if seen[d.Index] {
			return nil, &responseShapeError{
				msg: fmt.Sprintf("embedding response repeats index %d", d.Index),
			}
		}
		seen[d.Index] = true

		if len(d.Embedding) == 0 {
			return nil, &responseShapeError{
				msg: fmt.Sprintf("embedding response index %d has no vector", d.Index),
			}
		}
		if dim > 0 && len(d.Embedding) != dim {
			return nil, fmt.Errorf("embedding dimension mismatch at index %d: got %d, want %d",
				d.Index, len(d.Embedding), dim)
		}
		if err := validateVector(d.Embedding); err != nil {
			return nil, fmt.Errorf("embedding at index %d: %w", d.Index, err)
		}
		out[d.Index] = d.Embedding
	}

	for i, ok := range seen {
		if !ok {
			return nil, &responseShapeError{
				msg: fmt.Sprintf("embedding response is missing index %d", i),
			}
		}
	}
	return out, nil
}

func validateVector(v []float32) error {
	nonZero := false
	for _, x := range v {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return fmt.Errorf("contains non-finite component")
		}
		if x != 0 {
			nonZero = true
		}
	}
	if !nonZero {
		return fmt.Errorf("is an all-zero vector")
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// CosineSimilarity computes similarity between two vectors
func CosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		normA += float64(a[i]) * float64(a[i])
		normB += float64(b[i]) * float64(b[i])
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (sqrt(normA) * sqrt(normB))
}

func sqrt(x float64) float64 {
	if x <= 0 {
		return 0
	}
	z := x
	for i := 0; i < 50; i++ {
		z -= (z*z - x) / (2 * z)
	}
	return z
}

package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	CollectionChunks    = "kae_chunks"     // raw ingested source chunks
	CollectionNodes     = "kae_nodes"      // graph nodes across all runs
	CollectionMetaGraph = "kae_meta_graph" // persistent cross-run concept graph
	// VectorDim is the default embedding size KAE writes: google/gemini-embedding-2
	// at full quality. Clients can be built for another size with WithDimensions;
	// a collection configured for a different size is refused, never reused.
	VectorDim = 3072
)

// Client wraps the Qdrant REST API
type Client struct {
	baseURL        string
	http           *http.Client
	writeAttempts  int
	retryBaseDelay time.Duration
	dim            int
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL:        baseURL,
		http:           &http.Client{Timeout: 30 * time.Second},
		writeAttempts:  3,
		retryBaseDelay: 250 * time.Millisecond,
		dim:            VectorDim,
	}
}

// WithDimensions sets the vector size this client writes, creates and queries.
// It must match the embedding model; a mismatch with an existing collection is
// an error, not a silent overwrite.
func (c *Client) WithDimensions(dim int) *Client {
	if dim > 0 {
		c.dim = dim
	}
	return c
}

// Dimensions reports the vector size this client expects.
func (c *Client) Dimensions() int { return c.dim }

// WithRetryPolicy overrides how many times a write is attempted and the first
// backoff delay. Later attempts double the delay. Values <= 0 are ignored.
func (c *Client) WithRetryPolicy(attempts int, baseDelay time.Duration) *Client {
	if attempts > 0 {
		c.writeAttempts = attempts
	}
	if baseDelay > 0 {
		c.retryBaseDelay = baseDelay
	}
	return c
}

// APIError is a Qdrant failure that keeps the HTTP status so callers can decide
// whether retrying is worthwhile.
type APIError struct {
	Op     string
	Status int // 0 for transport failures
	Body   string
	Err    error
}

func (e *APIError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("qdrant %s: %v", e.Op, e.Err)
	}
	return fmt.Sprintf("qdrant %s → %d: %s", e.Op, e.Status, e.Body)
}

func (e *APIError) Unwrap() error { return e.Err }

// Retryable reports whether the failure is likely transient.
func (e *APIError) Retryable() bool {
	return e.Status == 0 || e.Status == http.StatusTooManyRequests || e.Status >= 500
}

// ── Chunk storage ─────────────────────────────────────────────────────────────

// Chunk is a source passage stored in Qdrant
type Chunk struct {
	ID               string
	Text             string
	Source           string  // URL or title
	RunTopic         string  // what the run was exploring when this was ingested
	SemanticDomain   string  // what this chunk is actually about (content classification)
	DomainConfidence float64 // classifier confidence 0.0–1.0
	RunID            string  // which KAE run produced this
	// LensCorrection marks AI-generated correction provenance (issue #7).
	// kae-lens writes lens_correction=true on chunks it injects; losing the
	// flag at the store boundary makes an AI correction indistinguishable
	// from a primary source passage.
	LensCorrection bool
	Vector         []float32

	// Embedding-space manifest recorded with the vector (issue #13). Without
	// these, a reader can only guess the producer model from the dimensions.
	EmbeddingModel string
	EmbeddingDims  int
	EmbeddingSpace string // compact identity: model:dimensions:distance:version

	// Provenance (issue #12). ChunkID/PointID identify this run occurrence;
	// the remaining fields identify the evidence independently of the run.
	ChunkID        string
	PointID        uint64
	SourceID       string
	SourceNativeID string
	SourceVersion  string
	Coverage       string
	ContentKind    string
	Rights         string
	Locator        string
	ChunkIndex     int
	ChunkCount     int
	ContentHash    string
	EvidenceID     string
	Extractor      string
	Chunker        string
}

// PointIDOf returns the Qdrant point ID used for a deterministic chunk ID.
func PointIDOf(id string) uint64 { return pointID(id) }

// StoreChunk upserts a text chunk with its embedding.
func (c *Client) StoreChunk(chunk *Chunk) error {
	return c.StoreChunks([]*Chunk{chunk})
}

// StoreChunks upserts a batch of chunks in one request. It validates every
// vector against the collection's embedding space first (issue #11) and only
// reports success when Qdrant acknowledges the write as completed. Validation
// failures happen before any HTTP call, so a malformed batch cannot partially
// poison the collection.
func (c *Client) StoreChunks(chunks []*Chunk) error {
	if len(chunks) == 0 {
		return nil
	}

	points := make([]map[string]any, 0, len(chunks))
	for i, chunk := range chunks {
		if chunk == nil {
			return fmt.Errorf("chunk %d is nil", i)
		}
		if chunk.ID == "" {
			return fmt.Errorf("chunk %d has no id", i)
		}
		if err := validateVector(chunk.Vector, c.dim); err != nil {
			return fmt.Errorf("chunk %q: %w", chunk.ID, err)
		}

		payload := map[string]any{
			"text":              chunk.Text,
			"source":            chunk.Source,
			"run_topic":         chunk.RunTopic,
			"semantic_domain":   chunk.SemanticDomain,
			"domain_confidence": chunk.DomainConfidence,
			"run_id":            chunk.RunID,
			"lens_correction":   chunk.LensCorrection,
			"chunk_id":          chunk.ID,
			"point_id":          pointID(chunk.ID),
		}
		putIfSet := func(key, value string) {
			if value != "" {
				payload[key] = value
			}
		}
		putIfSet("source_id", chunk.SourceID)
		putIfSet("source_native_id", chunk.SourceNativeID)
		putIfSet("source_version", chunk.SourceVersion)
		putIfSet("coverage", chunk.Coverage)
		putIfSet("content_kind", chunk.ContentKind)
		putIfSet("rights", chunk.Rights)
		putIfSet("locator", chunk.Locator)
		putIfSet("content_hash", chunk.ContentHash)
		putIfSet("evidence_id", chunk.EvidenceID)
		putIfSet("extractor", chunk.Extractor)
		putIfSet("chunker", chunk.Chunker)
		if chunk.ChunkCount > 0 {
			payload["chunk_index"] = chunk.ChunkIndex
			payload["chunk_count"] = chunk.ChunkCount
		}
		// Only record a manifest when the caller knows it; an empty value is
		// an honest "unknown", not a space name.
		if chunk.EmbeddingModel != "" {
			payload["embedding_model"] = chunk.EmbeddingModel
		}
		if chunk.EmbeddingDims > 0 {
			payload["embedding_dims"] = chunk.EmbeddingDims
		}
		if chunk.EmbeddingSpace != "" {
			payload["embedding_space"] = chunk.EmbeddingSpace
		}

		points = append(points, map[string]any{
			"id":      pointID(chunk.ID),
			"vector":  chunk.Vector,
			"payload": payload,
		})
	}
	return c.upsertPoints(CollectionChunks, points)
}

// VerifyChunks reads chunk IDs back from the collection and reports which ones
// are actually persisted. An acknowledged upsert is not proof of storage, so
// callers that treat chunks as evidence verify before claiming success.
func (c *Client) VerifyChunks(ids []string) (map[string]bool, error) {
	found := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return found, nil
	}

	hashed := make([]uint64, 0, len(ids))
	byHash := make(map[uint64]string, len(ids))
	for _, id := range ids {
		h := pointID(id)
		hashed = append(hashed, h)
		byHash[h] = id
	}

	data, err := c.post(fmt.Sprintf("/collections/%s/points", CollectionChunks), map[string]any{
		"ids":          hashed,
		"with_payload": false,
		"with_vector":  false,
	})
	if err != nil {
		return nil, err
	}

	var result struct {
		Result []struct {
			ID any `json:"id"`
		} `json:"result"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // point IDs are uint64; float64 would lose the low bits
	if err := dec.Decode(&result); err != nil {
		return nil, fmt.Errorf("verify unmarshal: %w", err)
	}
	for _, p := range result.Result {
		h, ok := asUint64(p.ID)
		if !ok {
			continue
		}
		if id, ok := byHash[h]; ok {
			found[id] = true
		}
	}
	return found, nil
}

// validateQueryVector refuses to search a collection with a vector from a
// different embedding space; raw similarity scores would be meaningless.
func validateQueryVector(v []float32, collection string, dim int) error {
	if len(v) != dim {
		return fmt.Errorf("query vector has %d dimensions but collection %s expects %d; refusing to compare across embedding spaces",
			len(v), collection, dim)
	}
	return nil
}

// validateVector enforces the vector shape the collection expects.
func validateVector(v []float32, dim int) error {
	if len(v) != dim {
		return fmt.Errorf("embedding dimension %d does not match collection dimension %d", len(v), dim)
	}
	nonZero := false
	for _, x := range v {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return fmt.Errorf("embedding contains non-finite component")
		}
		if x != 0 {
			nonZero = true
		}
	}
	if !nonZero {
		return fmt.Errorf("embedding is an all-zero vector")
	}
	return nil
}

func asUint64(v any) (uint64, bool) {
	switch n := v.(type) {
	case float64:
		return uint64(n), true
	case uint64:
		return n, true
	case int64:
		return uint64(n), true
	case json.Number:
		u, err := strconv.ParseUint(n.String(), 10, 64)
		return u, err == nil
	}
	return 0, false
}

// SearchChunks finds the top-k semantically similar chunks to a query vector
func (c *Client) SearchChunks(vector []float32, topK int, filter map[string]any) ([]*Chunk, error) {
	if err := validateQueryVector(vector, CollectionChunks, c.dim); err != nil {
		return nil, err
	}
	body := map[string]any{
		"vector":       vector,
		"limit":        topK,
		"with_payload": true,
	}
	if filter != nil {
		body["filter"] = filter
	}

	data, err := c.post(fmt.Sprintf("/collections/%s/points/search", CollectionChunks), body)
	if err != nil {
		return nil, err
	}

	var result struct {
		Result []struct {
			ID      any            `json:"id"`
			Score   float64        `json:"score"`
			Payload map[string]any `json:"payload"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("search unmarshal: %w", err)
	}

	chunks := make([]*Chunk, 0, len(result.Result))
	for _, r := range result.Result {
		chunks = append(chunks, &Chunk{
			ID:               fmt.Sprintf("%v", r.ID),
			Text:             strVal(r.Payload, "text"),
			Source:           strVal(r.Payload, "source"),
			RunTopic:         strVal(r.Payload, "run_topic"),
			SemanticDomain:   strVal(r.Payload, "semantic_domain"),
			DomainConfidence: floatVal(r.Payload, "domain_confidence"),
			RunID:            strVal(r.Payload, "run_id"),
			LensCorrection:   boolVal(r.Payload, "lens_correction"),
			EmbeddingModel:   strVal(r.Payload, "embedding_model"),
			EmbeddingDims:    intVal(r.Payload, "embedding_dims"),
			EmbeddingSpace:   strVal(r.Payload, "embedding_space"),
			ChunkID:          strVal(r.Payload, "chunk_id"),
			PointID:          uint64(intVal(r.Payload, "point_id")),
			SourceID:         strVal(r.Payload, "source_id"),
			SourceNativeID:   strVal(r.Payload, "source_native_id"),
			SourceVersion:    strVal(r.Payload, "source_version"),
			Coverage:         strVal(r.Payload, "coverage"),
			ContentKind:      strVal(r.Payload, "content_kind"),
			Rights:           strVal(r.Payload, "rights"),
			Locator:          strVal(r.Payload, "locator"),
			ChunkIndex:       intVal(r.Payload, "chunk_index"),
			ChunkCount:       intVal(r.Payload, "chunk_count"),
			ContentHash:      strVal(r.Payload, "content_hash"),
			EvidenceID:       strVal(r.Payload, "evidence_id"),
			Extractor:        strVal(r.Payload, "extractor"),
			Chunker:          strVal(r.Payload, "chunker"),
		})
	}
	return chunks, nil
}

// ── Node persistence ──────────────────────────────────────────────────────────

// NodeRecord is a persisted graph node across runs
type NodeRecord struct {
	ID               string
	Label            string
	Domain           string
	RunID            string
	Weight           float64
	Anomaly          bool
	Sources          []string
	DomainConfidence float64 // carried up from the source chunk (KAE hardening: receipts must survive the layer)
	Cycle            int
	Vector           []float32 // embedding of the node label
	// Provenance (issue #12): primary vs derived, and the stored point IDs
	// that back the claim.
	Origin      string
	EvidenceIDs []string
	// Embedding-space manifest for the node vector (issue #13).
	EmbeddingModel string
	EmbeddingDims  int
	EmbeddingSpace string
}

// StoreNode persists a graph node with its embedding for cross-run comparison.
// KAE hardening (2026-11-28): node now carries `sources` and `domain_confidence`
// forward from the chunk layer so a node (a claim in the graph) has an address and
// a confidence, instead of being a bare un-sourced label.
func (c *Client) StoreNode(node *NodeRecord) error {
	payload := map[string]any{
		"label":   node.Label,
		"domain":  node.Domain,
		"run_id":  node.RunID,
		"weight":  node.Weight,
		"anomaly": node.Anomaly,
		"cycle":   node.Cycle,
		"sources": node.Sources,
	}
	if node.DomainConfidence > 0 {
		payload["domain_confidence"] = node.DomainConfidence
	}
	if node.Origin != "" {
		payload["origin"] = node.Origin
	}
	if len(node.EvidenceIDs) > 0 {
		payload["evidence_ids"] = node.EvidenceIDs
	}
	if node.EmbeddingModel != "" {
		payload["embedding_model"] = node.EmbeddingModel
	}
	if node.EmbeddingDims > 0 {
		payload["embedding_dims"] = node.EmbeddingDims
	}
	if node.EmbeddingSpace != "" {
		payload["embedding_space"] = node.EmbeddingSpace
	}
	point := map[string]any{
		"id":      pointID(node.ID),
		"vector":  node.Vector,
		"payload": payload,
	}
	return c.upsertPoints(CollectionNodes, []map[string]any{point})
}

// FindSimilarNodes finds semantically similar nodes — used for cross-run convergence
func (c *Client) FindSimilarNodes(vector []float32, topK int, excludeRunID string) ([]*NodeRecord, error) {
	if err := validateQueryVector(vector, CollectionNodes, c.dim); err != nil {
		return nil, err
	}
	body := map[string]any{
		"vector":       vector,
		"limit":        topK,
		"with_payload": true,
	}

	// Optionally exclude the current run to find cross-run matches
	if excludeRunID != "" {
		body["filter"] = map[string]any{
			"must_not": []map[string]any{
				{"key": "run_id", "match": map[string]any{"value": excludeRunID}},
			},
		}
	}

	data, err := c.post(fmt.Sprintf("/collections/%s/points/search", CollectionNodes), body)
	if err != nil {
		return nil, err
	}

	var result struct {
		Result []struct {
			ID      any            `json:"id"`
			Score   float64        `json:"score"`
			Payload map[string]any `json:"payload"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("node search unmarshal: %w", err)
	}

	nodes := make([]*NodeRecord, 0, len(result.Result))
	for _, r := range result.Result {
		nodes = append(nodes, &NodeRecord{
			ID:          fmt.Sprintf("%v", r.ID),
			Label:       strVal(r.Payload, "label"),
			Domain:      strVal(r.Payload, "domain"),
			RunID:       strVal(r.Payload, "run_id"),
			Weight:      floatVal(r.Payload, "weight"),
			Anomaly:     boolVal(r.Payload, "anomaly"),
			Cycle:       intVal(r.Payload, "cycle"),
			Origin:      strVal(r.Payload, "origin"),
			EvidenceIDs: strSlice(r.Payload, "evidence_ids"),
		})
	}
	return nodes, nil
}

// ── Collection management ─────────────────────────────────────────────────────

// EnsureCollections creates collections if they don't exist and rejects
// existing collections configured for a different embedding space. Returning
// success for any HTTP 200 hid incompatible collections (issue #13).
func (c *Client) EnsureCollections() error {
	for _, name := range []string{CollectionChunks, CollectionNodes} {
		if err := c.ensureCollection(name); err != nil {
			return fmt.Errorf("ensure %s: %w", name, err)
		}
	}
	return c.EnsureMetaGraphCollection()
}

// VectorConfig is one vector space declared by a collection.
type VectorConfig struct {
	Name     string
	Size     int
	Distance string
}

// CollectionConfig is the subset of a collection's configuration KAE verifies
// before it trusts the collection with vectors.
type CollectionConfig struct {
	Vectors []VectorConfig
}

// CollectionConfig fetches and parses a collection's vector configuration.
func (c *Client) CollectionConfig(name string) (*CollectionConfig, error) {
	data, err := c.get("/collections/" + name)
	if err != nil {
		return nil, err
	}

	var res struct {
		Result struct {
			Config struct {
				Params struct {
					Vectors json.RawMessage `json:"vectors"`
				} `json:"params"`
			} `json:"config"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("collection config unmarshal: %w", err)
	}
	return parseCollectionVectors(res.Result.Config.Params.Vectors)
}

func parseCollectionVectors(raw json.RawMessage) (*CollectionConfig, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("collection config has no vector definition")
	}

	// Unnamed vector: {"size":1536,"distance":"Cosine",...}
	var single VectorConfig
	if err := json.Unmarshal(raw, &single); err == nil && single.Size > 0 {
		single.Name = ""
		return &CollectionConfig{Vectors: []VectorConfig{single}}, nil
	}

	// Named vectors: {"text":{"size":1536,"distance":"Cosine"},...}
	var named map[string]VectorConfig
	if err := json.Unmarshal(raw, &named); err != nil {
		return nil, fmt.Errorf("collection vector config unmarshal: %w", err)
	}
	if len(named) == 0 {
		return nil, fmt.Errorf("collection declares no vectors")
	}
	names := make([]string, 0, len(named))
	for name := range named {
		names = append(names, name)
	}
	sort.Strings(names)

	cfg := &CollectionConfig{Vectors: make([]VectorConfig, 0, len(names))}
	for _, name := range names {
		v := named[name]
		v.Name = name
		cfg.Vectors = append(cfg.Vectors, v)
	}
	return cfg, nil
}

// verifyCollection refuses to use a collection whose vector space differs from
// what KAE writes. A size/distance mismatch produces points that look stored but
// cannot be searched as intended, so it is an error rather than a warning.
func (c *Client) verifyCollection(name string, cfg *CollectionConfig) error {
	if len(cfg.Vectors) != 1 {
		return fmt.Errorf("collection %s declares %d vector spaces; KAE expects exactly one",
			name, len(cfg.Vectors))
	}
	v := cfg.Vectors[0]
	if v.Size != c.dim {
		return fmt.Errorf("collection %s has vector size %d but KAE writes %d-dim vectors; "+
			"refusing to use it (recreate the collection or fix EMBEDDINGS_DIM)", name, v.Size, c.dim)
	}
	if !strings.EqualFold(v.Distance, "Cosine") {
		return fmt.Errorf("collection %s uses %q distance but KAE scores with cosine; refusing to use it",
			name, v.Distance)
	}
	return nil
}

func (c *Client) ensureCollection(name string) error {
	cfg, err := c.CollectionConfig(name)
	if err == nil {
		return c.verifyCollection(name, cfg)
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		return err
	}

	// Create it
	body := map[string]any{
		"vectors": map[string]any{
			"size":     c.dim,
			"distance": "Cosine",
		},
	}
	_, err = c.put("/collections/"+name, body)
	return err
}

// ── HTTP helpers ──────────────────────────────────────────────────────────────

func (c *Client) upsertPoints(collection string, points []map[string]any) error {
	if len(points) == 0 {
		return nil
	}

	// wait=true makes Qdrant apply the write before answering, so a
	// "completed" acknowledgement is meaningful rather than a queue receipt.
	data, err := c.doRetry(
		"PUT",
		fmt.Sprintf("/collections/%s/points?wait=true", collection),
		map[string]any{"points": points},
	)
	if err != nil {
		return err
	}

	var ack struct {
		Status string `json:"status"`
		Result struct {
			Status string `json:"status"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &ack); err != nil {
		return fmt.Errorf("qdrant upsert %s: unreadable acknowledgement: %w", collection, err)
	}
	if ack.Status != "" && ack.Status != "ok" {
		return fmt.Errorf("qdrant upsert %s: status %q", collection, ack.Status)
	}
	if ack.Result.Status != "completed" {
		return fmt.Errorf("qdrant upsert %s was not completed (status %q); data may not be persisted",
			collection, ack.Result.Status)
	}
	return nil
}

func (c *Client) post(path string, body any) ([]byte, error) {
	return c.do("POST", path, body)
}

func (c *Client) put(path string, body any) ([]byte, error) {
	return c.do("PUT", path, body)
}

func (c *Client) get(path string) ([]byte, error) {
	return c.do("GET", path, nil)
}

// doRetry retries writes on transient failures with bounded exponential
// backoff. Non-retryable errors are returned immediately.
func (c *Client) doRetry(method, path string, body any) ([]byte, error) {
	attempts := c.writeAttempts
	if attempts <= 0 {
		attempts = 1
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			time.Sleep(c.retryBaseDelay << (attempt - 1))
		}
		data, err := c.do(method, path, body)
		if err == nil {
			return data, nil
		}
		lastErr = err

		var apiErr *APIError
		if !errors.As(err, &apiErr) || !apiErr.Retryable() {
			return nil, err
		}
	}
	return nil, fmt.Errorf("qdrant %s %s failed after %d attempts: %w", method, path, attempts, lastErr)
}

func (c *Client) do(method, path string, body any) ([]byte, error) {
	var reader io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("qdrant %s %s: marshal: %w", method, path, err)
		}
		reader = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &APIError{Op: method + " " + path, Err: err}
	}
	defer resp.Body.Close()

	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, &APIError{Op: method + " " + path, Status: resp.StatusCode, Body: string(data)}
	}
	return data, nil
}

// ── Payload helpers ───────────────────────────────────────────────────────────

func strVal(m map[string]any, k string) string {
	if v, ok := m[k]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func floatVal(m map[string]any, k string) float64 {
	if v, ok := m[k]; ok {
		if f, ok := v.(float64); ok {
			return f
		}
	}
	return 0
}

func intVal(m map[string]any, k string) int {
	if v, ok := m[k]; ok {
		switch n := v.(type) {
		case float64:
			return int(n)
		case int:
			return n
		}
	}
	return 0
}

func strSlice(m map[string]any, k string) []string {
	raw, ok := m[k].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func boolVal(m map[string]any, k string) bool {
	if v, ok := m[k]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

// pointID converts a string key to a uint64 for Qdrant compatibility
func pointID(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

// ── Meta-graph types ──────────────────────────────────────────────────────────

// RunOccurrenceRecord tracks a single run's contribution to a meta-node.
type RunOccurrenceRecord struct {
	RunID   string  `json:"run_id"`
	Cycle   int     `json:"cycle"`
	Weight  float64 `json:"weight"`
	Anomaly bool    `json:"anomaly"`
}

// MetaNodeRecord is a persistent cross-run concept node in kae_meta_graph.
type MetaNodeRecord struct {
	ID              string
	Concept         string
	FirstSeen       int64 // unix timestamp
	RunOccurrences  []RunOccurrenceRecord
	TotalWeight     float64
	AvgAnomaly      float64
	Domains         []string
	IsAttractor     bool
	OccurrenceCount int
	Vector          []float32
	// Provenance (issue #12/#13). A meta-node is an aggregate derived from
	// primary nodes, so it records the evidence it was built from and the
	// embedding-space manifest of the vector it stores. Historical meta-nodes
	// have neither; an empty value stays absent rather than being guessed.
	Origin         string
	EvidenceIDs    []string
	EmbeddingModel string
	EmbeddingDims  int
	EmbeddingSpace string
}

// ── Meta-graph methods ────────────────────────────────────────────────────────

// EnsureMetaGraphCollection creates kae_meta_graph if it does not exist.
func (c *Client) EnsureMetaGraphCollection() error {
	return c.ensureCollection(CollectionMetaGraph)
}

// UpsertMetaNode upserts a meta-node into kae_meta_graph.
func (c *Client) UpsertMetaNode(mn *MetaNodeRecord) error {
	var id uint64
	if mn.ID != "" {
		id = pointID(mn.ID)
	} else {
		id = pointID(mn.Concept)
		mn.ID = mn.Concept
	}

	occJSON, err := json.Marshal(mn.RunOccurrences)
	if err != nil {
		return fmt.Errorf("marshal run_occurrences: %w", err)
	}

	point := map[string]any{
		"id":     id,
		"vector": mn.Vector,
		"payload": map[string]any{
			"concept":          mn.Concept,
			"first_seen":       mn.FirstSeen,
			"total_weight":     mn.TotalWeight,
			"avg_anomaly":      mn.AvgAnomaly,
			"domains":          mn.Domains,
			"is_attractor":     mn.IsAttractor,
			"occurrence_count": mn.OccurrenceCount,
			"run_occurrences":  string(occJSON),
		},
	}
	payload := point["payload"].(map[string]any)
	if mn.Origin != "" {
		payload["origin"] = mn.Origin
	}
	if len(mn.EvidenceIDs) > 0 {
		payload["evidence_ids"] = mn.EvidenceIDs
	}
	if mn.EmbeddingModel != "" {
		payload["embedding_model"] = mn.EmbeddingModel
	}
	if mn.EmbeddingDims > 0 {
		payload["embedding_dims"] = mn.EmbeddingDims
	}
	if mn.EmbeddingSpace != "" {
		payload["embedding_space"] = mn.EmbeddingSpace
	}
	return c.upsertPoints(CollectionMetaGraph, []map[string]any{point})
}

// FindSimilarMetaNode searches kae_meta_graph for the closest meta-node.
// Returns nil, nil when no match exceeds threshold.
func (c *Client) FindSimilarMetaNode(vector []float32, threshold float64) (*MetaNodeRecord, error) {
	body := map[string]any{
		"vector":       vector,
		"limit":        1,
		"with_payload": true,
		"with_vector":  true,
	}

	data, err := c.post(fmt.Sprintf("/collections/%s/points/search", CollectionMetaGraph), body)
	if err != nil {
		return nil, err
	}

	var result struct {
		Result []struct {
			ID      any            `json:"id"`
			Score   float64        `json:"score"`
			Payload map[string]any `json:"payload"`
			Vector  []float32      `json:"vector"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("meta search unmarshal: %w", err)
	}

	if len(result.Result) == 0 || result.Result[0].Score < threshold {
		return nil, nil
	}

	r := result.Result[0]
	mn := metaNodeFromPayload(fmt.Sprintf("%v", r.ID), r.Payload)
	mn.Vector = r.Vector
	return mn, nil
}

// GetAllMetaNodes scrolls all meta-nodes from kae_meta_graph (up to limit).
func (c *Client) GetAllMetaNodes(limit int) ([]*MetaNodeRecord, error) {
	if limit <= 0 {
		limit = 1000
	}
	body := map[string]any{
		"limit":        limit,
		"with_payload": true,
		"with_vector":  true,
	}

	data, err := c.post(fmt.Sprintf("/collections/%s/points/scroll", CollectionMetaGraph), body)
	if err != nil {
		return nil, err
	}

	return unmarshalMetaScroll(data)
}

// GetAttractors returns meta-nodes with occurrence_count >= minOccurrences.
func (c *Client) GetAttractors(minOccurrences int) ([]*MetaNodeRecord, error) {
	body := map[string]any{
		"limit":        1000,
		"with_payload": true,
		"with_vector":  false,
		"filter": map[string]any{
			"must": []map[string]any{
				{
					"key": "occurrence_count",
					"range": map[string]any{
						"gte": minOccurrences,
					},
				},
			},
		},
	}

	data, err := c.post(fmt.Sprintf("/collections/%s/points/scroll", CollectionMetaGraph), body)
	if err != nil {
		return nil, err
	}

	return unmarshalMetaScroll(data)
}

// ScrollRunNodes returns all nodes from kae_nodes that belong to the given runID.
func (c *Client) ScrollRunNodes(runID string) ([]*NodeRecord, error) {
	body := map[string]any{
		"limit":        2000,
		"with_payload": true,
		"with_vector":  true,
		"filter": map[string]any{
			"must": []map[string]any{
				{"key": "run_id", "match": map[string]any{"value": runID}},
			},
		},
	}

	data, err := c.post(fmt.Sprintf("/collections/%s/points/scroll", CollectionNodes), body)
	if err != nil {
		return nil, err
	}

	var result struct {
		Result struct {
			Points []struct {
				ID      any            `json:"id"`
				Payload map[string]any `json:"payload"`
				Vector  []float32      `json:"vector"`
			} `json:"points"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("scroll nodes unmarshal: %w", err)
	}

	nodes := make([]*NodeRecord, 0, len(result.Result.Points))
	for _, p := range result.Result.Points {
		sources := strSliceVal(p.Payload, "sources")
		nodes = append(nodes, &NodeRecord{
			ID:               fmt.Sprintf("%v", p.ID),
			Label:            strVal(p.Payload, "label"),
			Domain:           strVal(p.Payload, "domain"),
			RunID:            strVal(p.Payload, "run_id"),
			Weight:           floatVal(p.Payload, "weight"),
			Anomaly:          boolVal(p.Payload, "anomaly"),
			Sources:          sources,
			DomainConfidence: floatVal(p.Payload, "domain_confidence"),
			Cycle:            intVal(p.Payload, "cycle"),
			Vector:           p.Vector,
			Origin:           strVal(p.Payload, "origin"),
			EvidenceIDs:      strSliceVal(p.Payload, "evidence_ids"),
			EmbeddingModel:   strVal(p.Payload, "embedding_model"),
			EmbeddingDims:    intVal(p.Payload, "embedding_dims"),
			EmbeddingSpace:   strVal(p.Payload, "embedding_space"),
		})
	}
	return nodes, nil
}

// ── meta-graph internal helpers ───────────────────────────────────────────────

func unmarshalMetaScroll(data []byte) ([]*MetaNodeRecord, error) {
	var result struct {
		Result struct {
			Points []struct {
				ID      any            `json:"id"`
				Payload map[string]any `json:"payload"`
				Vector  []float32      `json:"vector"`
			} `json:"points"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("meta scroll unmarshal: %w", err)
	}

	nodes := make([]*MetaNodeRecord, 0, len(result.Result.Points))
	for _, p := range result.Result.Points {
		mn := metaNodeFromPayload(fmt.Sprintf("%v", p.ID), p.Payload)
		mn.Vector = p.Vector
		nodes = append(nodes, mn)
	}
	return nodes, nil
}

func metaNodeFromPayload(id string, payload map[string]any) *MetaNodeRecord {
	mn := &MetaNodeRecord{
		ID:              id,
		Concept:         strVal(payload, "concept"),
		FirstSeen:       int64(floatVal(payload, "first_seen")),
		TotalWeight:     floatVal(payload, "total_weight"),
		AvgAnomaly:      floatVal(payload, "avg_anomaly"),
		Domains:         strSliceVal(payload, "domains"),
		IsAttractor:     boolVal(payload, "is_attractor"),
		OccurrenceCount: intVal(payload, "occurrence_count"),
		Origin:          strVal(payload, "origin"),
		EvidenceIDs:     strSliceVal(payload, "evidence_ids"),
		EmbeddingModel:  strVal(payload, "embedding_model"),
		EmbeddingDims:   intVal(payload, "embedding_dims"),
		EmbeddingSpace:  strVal(payload, "embedding_space"),
	}

	if raw, ok := payload["run_occurrences"]; ok {
		var s string
		switch v := raw.(type) {
		case string:
			s = v
		default:
			b, _ := json.Marshal(v)
			s = string(b)
		}
		_ = json.Unmarshal([]byte(s), &mn.RunOccurrences)
	}

	return mn
}

func strSliceVal(m map[string]any, k string) []string {
	v, ok := m[k]
	if !ok {
		return nil
	}
	switch val := v.(type) {
	case []string:
		return val
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

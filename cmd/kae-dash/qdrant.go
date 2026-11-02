package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	collectionNodes  = "kae_nodes"
	collectionChunks = "kae_chunks"
	collectionMeta   = "kae_meta_graph"
)

type Qdrant struct {
	base   string
	client *http.Client
}

func NewQdrant(base string) *Qdrant {
	return &Qdrant{
		base:   strings.TrimRight(base, "/"),
		client: &http.Client{Timeout: 8 * time.Second},
	}
}

type qdrantPoint struct {
	ID      any            `json:"id"`
	Payload map[string]any `json:"payload"`
}

type qdrantScroll struct {
	Result struct {
		Points         []qdrantPoint `json:"points"`
		NextPageOffset any           `json:"next_page_offset"`
	} `json:"result"`
}

func (q *Qdrant) scroll(ctx context.Context, collection string, payloadFields []string, limit int) ([]qdrantPoint, error) {
	var all []qdrantPoint
	var offset any
	for page := 0; page < 25; page++ {
		body := map[string]any{
			"limit":        limit,
			"with_payload": payloadFields,
			"with_vector":  false,
		}
		if offset != nil {
			body["offset"] = offset
		}
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			q.base+"/collections/"+collection+"/points/scroll", bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := q.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", collection, err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: status %d: %s", collection, resp.StatusCode, truncate(string(raw), 200))
		}
		var out qdrantScroll
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&out); err != nil {
			return nil, fmt.Errorf("%s: decode: %w", collection, err)
		}
		all = append(all, out.Result.Points...)
		if out.Result.NextPageOffset == nil {
			break
		}
		offset = out.Result.NextPageOffset
	}
	return all, nil
}

type collectionCount struct {
	Points int
	Status string
	Error  string
}

func (q *Qdrant) counts(ctx context.Context) map[string]collectionCount {
	out := make(map[string]collectionCount, 3)
	for _, name := range []string{collectionNodes, collectionChunks, collectionMeta} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.base+"/collections/"+name, nil)
		if err != nil {
			out[name] = collectionCount{Error: err.Error()}
			continue
		}
		resp, err := q.client.Do(req)
		if err != nil {
			out[name] = collectionCount{Error: err.Error()}
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			out[name] = collectionCount{Error: fmt.Sprintf("status %d", resp.StatusCode)}
			continue
		}
		var body struct {
			Result struct {
				Status      string `json:"status"`
				PointsCount *int   `json:"points_count"`
			} `json:"result"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			out[name] = collectionCount{Error: err.Error()}
			continue
		}
		count := 0
		if body.Result.PointsCount != nil {
			count = *body.Result.PointsCount
		}
		out[name] = collectionCount{Points: count, Status: body.Result.Status}
	}
	return out
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

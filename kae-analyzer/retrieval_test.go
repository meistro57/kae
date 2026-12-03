package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDropSelfMatches(t *testing.T) {
	hits := []retrievalHit{
		{ID: "a", Text: "  exact   passage ", Source: "alpha.org", Score: 0.99},
		{ID: "b", Text: "different", Source: "alpha.org", Score: 0.8},
	}
	kept, self := dropSelfMatches(hits, "exact passage")
	if !self {
		t.Fatal("self-match not detected")
	}
	if len(kept) != 1 || kept[0].ID != "b" {
		t.Fatalf("kept = %+v", kept)
	}
}

func TestFirstExpectedRank(t *testing.T) {
	hits := []retrievalHit{
		{Source: "other.org"},
		{Source: "https://Alpha.org/abs/1"},
	}
	if rank := firstExpectedRank(hits, []string{"alpha.org"}); rank != 2 {
		t.Fatalf("rank = %d, want 2", rank)
	}
	if rank := firstExpectedRank(hits, []string{"missing"}); rank != 0 {
		t.Fatalf("rank = %d, want 0", rank)
	}
}

func TestLoadRetrievalQueries(t *testing.T) {
	dir := t.TempDir()

	arrayPath := filepath.Join(dir, "array.json")
	_ = os.WriteFile(arrayPath, []byte(`[
		{"query":"q1","expected_sources":["a"]},
		{"query":"q2","kind":"negative"}
	]`), 0o644)
	list, err := loadRetrievalQueries(arrayPath)
	if err != nil {
		t.Fatalf("array form: %v", err)
	}
	if len(list) != 2 || list[0].Kind != "positive" || list[1].Kind != "negative" {
		t.Fatalf("queries: %+v", list)
	}

	wrapPath := filepath.Join(dir, "wrapper.json")
	_ = os.WriteFile(wrapPath, []byte(`{"queries":[{"query":"q","expected_sources":["a"]}]}`), 0o644)
	if list, err := loadRetrievalQueries(wrapPath); err != nil || len(list) != 1 {
		t.Fatalf("wrapper form: %v %+v", err, list)
	}

	badPath := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(badPath, []byte(`[{"query":"q","kind":"positive"}]`), 0o644)
	if _, err := loadRetrievalQueries(badPath); err == nil {
		t.Fatal("positive query without expected_sources must be rejected")
	}
}

func TestRunRetrievalCheckScoresPositivesAndNegatives(t *testing.T) {
	queries := []retrievalQuery{
		{Query: "alpha question", Kind: "positive", ExpectedSources: []string{"alpha.org"}},
		{Query: "missing question", Kind: "positive", ExpectedSources: []string{"nothing.example"}},
		{Query: "unrelated question", Kind: "negative"},
	}

	report, err := runRetrievalCheck("kae_chunks", queries, 5, 0.5, retrievalDeps{
		CorpusPoints: 100,
		Space:        "test:4:Cosine:v1",
		Embed: func(texts []string) ([][]float32, error) {
			out := make([][]float32, len(texts))
			for i := range texts {
				out[i] = []float32{float32(i + 1), 1}
			}
			return out, nil
		},
		Search: func(vec []float32, limit int) ([]retrievalHit, error) {
			switch int(vec[0]) {
			case 1:
				return []retrievalHit{
					{Source: "other.org", Score: 0.9},
					{Source: "https://alpha.org/abs/1", Score: 0.8},
				}, nil
			case 2:
				return []retrievalHit{{Source: "other.org", Score: 0.7}}, nil
			default:
				return []retrievalHit{{Source: "unrelated.org", Score: 0.2}}, nil
			}
		},
	})
	if err != nil {
		t.Fatalf("runRetrievalCheck: %v", err)
	}

	if report.Hits != 1 || report.Positives != 2 {
		t.Fatalf("hits=%d positives=%d", report.Hits, report.Positives)
	}
	if report.HitRate != 0.5 {
		t.Fatalf("hit-rate = %v, want 0.5", report.HitRate)
	}
	if report.MRR != 0.25 { // one rank-2 hit over two positives: 0.5/2
		t.Fatalf("MRR = %v, want 0.25", report.MRR)
	}
	if report.NegativePass != 1 || report.NegativeMax != 0.2 {
		t.Fatalf("negatives: pass=%d max=%v", report.NegativePass, report.NegativeMax)
	}
	if report.PositiveMinTop != 0.7 { // the weaker positive's top score
		t.Fatalf("positive floor = %v, want 0.7", report.PositiveMinTop)
	}
	if math.Abs(report.SeparationMargin-0.5) > 1e-9 { // 0.7 - 0.2
		t.Fatalf("margin = %v, want 0.5", report.SeparationMargin)
	}
	if report.Results[0].HitRank != 2 {
		t.Fatalf("first positive rank = %d", report.Results[0].HitRank)
	}
}

func TestRunRetrievalCheckExcludesSelfMatch(t *testing.T) {
	queries := []retrievalQuery{{
		Query: "exact stored passage", Kind: "positive", ExpectedSources: []string{"alpha.org"},
	}}

	report, err := runRetrievalCheck("kae_chunks", queries, 5, 0.5, retrievalDeps{
		CorpusPoints: 1,
		Space:        "test:4:Cosine:v1",
		Embed:        func(texts []string) ([][]float32, error) { return [][]float32{{1}}, nil },
		Search: func(vec []float32, limit int) ([]retrievalHit, error) {
			return []retrievalHit{
				{Text: "exact stored passage", Source: "alpha.org", Score: 0.99},
				{Text: "something else", Source: "other.org", Score: 0.4},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("runRetrievalCheck: %v", err)
	}
	if !report.Results[0].SelfMatch {
		t.Fatal("self-match was not recorded")
	}
	if report.Results[0].HitRank != 0 {
		t.Fatalf("self-match must not count as a hit; rank = %d", report.Results[0].HitRank)
	}
	found := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "self-match") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings do not mention the self-match: %v", report.Warnings)
	}
}

func TestRunRetrievalCheckRefusesEmptyCorpus(t *testing.T) {
	_, err := runRetrievalCheck("kae_chunks", []retrievalQuery{{Query: "q", Kind: "negative"}}, 5, 0.5,
		retrievalDeps{CorpusPoints: 0})
	if err == nil || !strings.Contains(err.Error(), "needs data") {
		t.Fatalf("expected insufficient-data error, got %v", err)
	}
}

func TestRunRetrievalCheckWarnsWithoutNegatives(t *testing.T) {
	report, err := runRetrievalCheck("kae_chunks", []retrievalQuery{{
		Query: "q", Kind: "positive", ExpectedSources: []string{"a"},
	}}, 5, 0.5, retrievalDeps{
		CorpusPoints: 1,
		Space:        "test:4:Cosine:v1",
		Embed:        func(texts []string) ([][]float32, error) { return [][]float32{{1}}, nil },
		Search:       func(vec []float32, limit int) ([]retrievalHit, error) { return nil, nil },
	})
	if err != nil {
		t.Fatalf("runRetrievalCheck: %v", err)
	}
	found := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "no negative queries") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a no-negatives warning: %v", report.Warnings)
	}
}

func TestEmbedSpaceValidatesResponses(t *testing.T) {
	t.Run("sends dimensions and returns input order", func(t *testing.T) {
		var got map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &got)
			_, _ = w.Write([]byte(`{"data":[
				{"index":1,"embedding":[0,2,0]},
				{"index":0,"embedding":[0,1,0]}
			]}`))
		}))
		defer srv.Close()

		space := embedSpace{URL: srv.URL, Model: "m", Dimensions: 3}
		vecs, err := space.embed([]string{"a", "b"})
		if err != nil {
			t.Fatalf("embed: %v", err)
		}
		if len(vecs) != 2 || vecs[0][1] != 1 || vecs[1][1] != 2 {
			t.Fatalf("vectors not reordered: %v", vecs)
		}
		if dims, _ := got["dimensions"].(float64); int(dims) != 3 {
			t.Fatalf("request dimensions = %v", got["dimensions"])
		}
	})

	t.Run("wrong dimension is not retried", func(t *testing.T) {
		var calls int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&calls, 1)
			_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[1,2]}]}`))
		}))
		defer srv.Close()

		space := embedSpace{URL: srv.URL, Model: "m", Dimensions: 3}
		if _, err := space.embed([]string{"a"}); err == nil {
			t.Fatal("expected dimension error")
		}
		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Fatalf("dimension mismatch should not retry; got %d calls", got)
		}
	})

	t.Run("short response is retried", func(t *testing.T) {
		var calls int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&calls, 1)
			_, _ = w.Write([]byte(`{"data":[]}`))
		}))
		defer srv.Close()

		space := embedSpace{URL: srv.URL, Model: "m", Dimensions: 3}
		_, err := space.embed([]string{"a"})
		if err == nil {
			t.Fatal("expected error for short response")
		}
		if got := atomic.LoadInt32(&calls); got != 3 {
			t.Fatalf("expected 3 attempts, got %d", got)
		}
	})
}

func TestRetrievalQueryFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "q.json")
	raw := `{"queries":[{"query":"independent question","expected_sources":["example.org"],"kind":"positive"}]}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	qs, err := loadRetrievalQueries(path)
	if err != nil || len(qs) != 1 {
		t.Fatalf("load: %v %+v", err, qs)
	}
	if qs[0].Query != "independent question" {
		t.Fatalf("query = %q", qs[0].Query)
	}
	_ = fmt.Sprintf
}

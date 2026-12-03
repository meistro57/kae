package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// Retrieval checks (issue #13): independent queries, negatives and
// counterexamples instead of self-matching a stored vector against the corpus
// that produced it. The check embeds each query in the configured space, searches
// the collection, and reports per-query evidence plus explicit confidence limits.

const (
	retrievalDefaultTop        = 5
	retrievalDefaultNegThresh  = 0.5
	retrievalDefaultModel      = "google/gemini-embedding-2"
	retrievalDefaultDimensions = 3072
)

type retrievalQuery struct {
	Query           string   `json:"query"`
	ExpectedSources []string `json:"expected_sources,omitempty"`
	Kind            string   `json:"kind"` // positive | negative
}

type retrievalHit struct {
	ID     string  `json:"id"`
	Score  float64 `json:"score"`
	Source string  `json:"source"`
	Text   string  `json:"text"`
}

type queryResult struct {
	Query      string  `json:"query"`
	Kind       string  `json:"kind"`
	HitRank    int     `json:"hit_rank,omitempty"` // 1-based; 0 = miss
	TopScore   float64 `json:"top_score"`
	TopSource  string  `json:"top_source,omitempty"`
	SelfMatch  bool    `json:"self_match_excluded,omitempty"`
	NegativeOK bool    `json:"negative_ok,omitempty"`
	Error      string  `json:"error,omitempty"`
}

type retrievalReport struct {
	Collection        string        `json:"collection"`
	Space             string        `json:"space"`
	Top               int           `json:"top"`
	NegativeThreshold float64       `json:"negative_threshold"`
	CorpusPoints      int64         `json:"corpus_points"`
	Queries           int           `json:"queries"`
	Positives         int           `json:"positives"`
	Negatives         int           `json:"negatives"`
	Hits              int           `json:"positive_hits"`
	HitRate           float64       `json:"hit_rate"`
	MRR               float64       `json:"mrr"`
	NegativePass      int           `json:"negative_pass"`
	NegativeMax       float64       `json:"negative_max_score"`
	PositiveMinTop    float64       `json:"positive_min_top_score"`
	SeparationMargin  float64       `json:"separation_margin"`
	Results           []queryResult `json:"results"`
	Warnings          []string      `json:"warnings"`
	GeneratedAt       time.Time     `json:"generated_at"`
}

func retrievalCheckCmd() *cobra.Command {
	var (
		collectionName    string
		queriesPath       string
		top               int
		negativeThreshold float64
		out               string
		asJSON            bool
	)
	cmd := &cobra.Command{
		Use:   "retrieval-check",
		Short: "Test retrieval with independent queries, negatives and counterexamples",
		Long: `Embed each query in the configured space, search the collection, and report
whether the expected source appears in the top results.

Positive queries need "expected_sources" (source URL/title substrings). Negative
queries have no expectation and pass when the best match scores below the
threshold. A hit whose stored text is identical to the query is flagged as a
self-match and excluded from scoring.

The output states its own limits: this is a hand-written query set, not a
statistical claim about the corpus.`,
		Example: `  kae-analyzer retrieval-check --queries queries.json --collection kae_chunks
  kae-analyzer retrieval-check --queries queries.json --top 10 --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			queries, err := loadRetrievalQueries(queriesPath)
			if err != nil {
				return err
			}

			space := loadEmbedSpace()
			points, err := auditCount(collectionName)
			if err != nil {
				return err
			}
			if points == 0 {
				return fmt.Errorf("collection %q has 0 points; a retrieval check needs data (ingest first)", collectionName)
			}

			report, err := runRetrievalCheck(collectionName, queries, top, negativeThreshold, retrievalDeps{
				CorpusPoints: points,
				Space:        space.String(),
				Embed:        space.embed,
				Search: func(vec []float32, limit int) ([]retrievalHit, error) {
					return searchCollection(collectionName, vec, limit)
				},
			})
			if err != nil {
				return err
			}

			var body string
			if asJSON {
				b, err := json.MarshalIndent(report, "", "  ")
				if err != nil {
					return err
				}
				body = string(b) + "\n"
			} else {
				body = renderRetrievalReport(report)
			}

			if out != "" {
				if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
					return err
				}
				fmt.Fprintf(os.Stderr, "wrote %s\n", out)
				return nil
			}
			fmt.Print(body)
			return nil
		},
	}
	cmd.Flags().StringVar(&collectionName, "collection", "kae_chunks", "collection to test")
	cmd.Flags().StringVar(&queriesPath, "queries", "", "JSON file with queries (required)")
	cmd.Flags().IntVar(&top, "top", retrievalDefaultTop, "results to inspect per query")
	cmd.Flags().Float64Var(&negativeThreshold, "negative-threshold", retrievalDefaultNegThresh,
		"negative queries pass when the top score is below this")
	cmd.Flags().StringVar(&out, "out", "", "write the report to a file instead of stdout")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit JSON instead of markdown")
	return cmd
}

func loadRetrievalQueries(path string) ([]retrievalQuery, error) {
	if path == "" {
		return nil, fmt.Errorf("--queries is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var list []retrievalQuery
	if err := json.Unmarshal(raw, &list); err == nil {
		return validateRetrievalQueries(list)
	}

	var wrapper struct {
		Queries []retrievalQuery `json:"queries"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, fmt.Errorf("queries file must be a JSON array or {\"queries\": [...]}: %w", err)
	}
	return validateRetrievalQueries(wrapper.Queries)
}

func validateRetrievalQueries(list []retrievalQuery) ([]retrievalQuery, error) {
	if len(list) == 0 {
		return nil, fmt.Errorf("queries file contains no queries")
	}
	for i := range list {
		list[i].Query = strings.TrimSpace(list[i].Query)
		if list[i].Query == "" {
			return nil, fmt.Errorf("query %d is empty", i+1)
		}
		switch list[i].Kind {
		case "":
			if len(list[i].ExpectedSources) > 0 {
				list[i].Kind = "positive"
			} else {
				list[i].Kind = "negative"
			}
		case "positive":
			if len(list[i].ExpectedSources) == 0 {
				return nil, fmt.Errorf("query %d is positive but has no expected_sources", i+1)
			}
		case "negative":
		default:
			return nil, fmt.Errorf("query %d has unknown kind %q (positive|negative)", i+1, list[i].Kind)
		}
	}
	return list, nil
}

type retrievalDeps struct {
	CorpusPoints int64
	Space        string
	Embed        func([]string) ([][]float32, error)
	Search       func([]float32, int) ([]retrievalHit, error)
}

func runRetrievalCheck(collection string, queries []retrievalQuery, top int, negThreshold float64, deps retrievalDeps) (*retrievalReport, error) {
	if top <= 0 {
		return nil, fmt.Errorf("--top must be positive")
	}
	if deps.CorpusPoints == 0 {
		return nil, fmt.Errorf("collection %q has 0 points; a retrieval check needs data (ingest first)", collection)
	}
	if deps.Embed == nil || deps.Search == nil {
		return nil, fmt.Errorf("retrieval check is missing an embedder or searcher")
	}

	texts := make([]string, len(queries))
	for i, q := range queries {
		texts[i] = q.Query
	}
	vecs, err := deps.Embed(texts)
	if err != nil {
		return nil, fmt.Errorf("embedding queries: %w", err)
	}
	if len(vecs) != len(queries) {
		return nil, fmt.Errorf("embedded %d queries, expected %d", len(vecs), len(queries))
	}

	report := &retrievalReport{
		Collection:        collection,
		Space:             deps.Space,
		Top:               top,
		NegativeThreshold: negThreshold,
		CorpusPoints:      deps.CorpusPoints,
		Queries:           len(queries),
		GeneratedAt:       time.Now().UTC(),
	}

	sumRR := 0.0
	positiveMin := math.MaxFloat64
	for i, q := range queries {
		res := queryResult{Query: q.Query, Kind: q.Kind}

		hits, err := deps.Search(vecs[i], top)
		if err != nil {
			res.Error = err.Error()
			report.Results = append(report.Results, res)
			continue
		}
		hits, selfMatch := dropSelfMatches(hits, q.Query)
		res.SelfMatch = selfMatch
		if len(hits) > 0 {
			res.TopScore = hits[0].Score
			res.TopSource = hits[0].Source
		}

		switch q.Kind {
		case "positive":
			report.Positives++
			if res.TopScore > 0 && res.TopScore < positiveMin {
				positiveMin = res.TopScore
			}
			res.HitRank = firstExpectedRank(hits, q.ExpectedSources)
			if res.HitRank > 0 {
				report.Hits++
				sumRR += 1.0 / float64(res.HitRank)
			}
		case "negative":
			report.Negatives++
			res.NegativeOK = res.TopScore < negThreshold
			if res.NegativeOK {
				report.NegativePass++
			}
			if res.TopScore > report.NegativeMax {
				report.NegativeMax = res.TopScore
			}
		}
		report.Results = append(report.Results, res)
	}

	if report.Positives > 0 {
		report.HitRate = float64(report.Hits) / float64(report.Positives)
		report.MRR = sumRR / float64(report.Positives)
	}
	if report.Positives > 0 && positiveMin < math.MaxFloat64 {
		report.PositiveMinTop = positiveMin
	}
	if report.Positives > 0 && report.Negatives > 0 {
		// A single comparable number: how far the weakest positive sits above
		// the strongest negative. Absolute cosine values are model-specific.
		report.SeparationMargin = report.PositiveMinTop - report.NegativeMax
	}
	if report.Negatives == 0 {
		report.Warnings = append(report.Warnings, "no negative queries: precision against unrelated text was not tested")
	}
	if report.Positives == 0 {
		report.Warnings = append(report.Warnings, "no positive queries: recall was not tested")
	}
	if report.Queries < 3 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("only %d queries: not a meaningful sample", report.Queries))
	}
	for _, r := range report.Results {
		if r.Error != "" {
			report.Warnings = append(report.Warnings, fmt.Sprintf("query failed: %s", r.Error))
		}
		if r.SelfMatch {
			report.Warnings = append(report.Warnings, "a stored passage matched the query text verbatim and was excluded as a self-match")
		}
	}
	return report, nil
}

// dropSelfMatches removes hits whose stored text equals the query. A query that
// matches its own text proves storage, not retrieval.
func dropSelfMatches(hits []retrievalHit, query string) ([]retrievalHit, bool) {
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	q := norm(query)
	out := make([]retrievalHit, 0, len(hits))
	self := false
	for _, h := range hits {
		if norm(h.Text) == q {
			self = true
			continue
		}
		out = append(out, h)
	}
	return out, self
}

// firstExpectedRank returns the 1-based rank of the first hit whose source
// contains any expected substring (case-insensitive), or 0.
func firstExpectedRank(hits []retrievalHit, expected []string) int {
	for rank, h := range hits {
		for _, want := range expected {
			if want != "" && strings.Contains(strings.ToLower(h.Source), strings.ToLower(want)) {
				return rank + 1
			}
		}
	}
	return 0
}

// embedSpace is the configured embedding space for query embedding. It mirrors
// the engine's defaults; the manifest is printed in the report so a reader can
// see which space the retrieval test ran in.
type embedSpace struct {
	URL        string
	Key        string
	Model      string
	Dimensions int
}

func loadEmbedSpace() embedSpace {
	s := embedSpace{
		URL:        strings.TrimSpace(os.Getenv("EMBEDDINGS_URL")),
		Key:        strings.TrimSpace(os.Getenv("EMBEDDINGS_KEY")),
		Model:      strings.TrimSpace(os.Getenv("EMBEDDINGS_MODEL")),
		Dimensions: retrievalDefaultDimensions,
	}
	if s.URL == "" {
		s.URL = "https://openrouter.ai/api/v1/embeddings"
	}
	if s.Key == "" {
		s.Key = strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY"))
	}
	if s.Model == "" {
		s.Model = retrievalDefaultModel
	}
	if v := strings.TrimSpace(os.Getenv("EMBEDDINGS_DIM")); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			s.Dimensions = n
		}
	}
	return s
}

func (s embedSpace) String() string {
	return fmt.Sprintf("%s:%d:Cosine:v1", s.Model, s.Dimensions)
}

var embedHTTP = &http.Client{Timeout: 60 * time.Second}

func (s embedSpace) embed(texts []string) ([][]float32, error) {
	payload := map[string]any{
		"model":      s.Model,
		"input":      texts,
		"dimensions": s.Dimensions,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 200 * time.Millisecond)
		}
		vecs, retry, err := s.embedOnce(body, len(texts))
		if err == nil {
			return vecs, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("embedding failed after 3 attempts: %w", lastErr)
}

func (s embedSpace) embedOnce(body []byte, want int) (vecs [][]float32, retry bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.Key != "" {
		req.Header.Set("Authorization", "Bearer "+s.Key)
	}

	resp, err := embedHTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode != http.StatusOK {
		retry := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, retry, fmt.Errorf("embed API %d: %s", resp.StatusCode, truncate(string(raw), 200))
	}

	var res struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, true, fmt.Errorf("embed response: %w", err)
	}
	if len(res.Data) != want {
		return nil, true, fmt.Errorf("embedding response returned %d vectors for %d queries", len(res.Data), want)
	}

	out := make([][]float32, want)
	seen := make([]bool, want)
	for _, d := range res.Data {
		if d.Index < 0 || d.Index >= want || seen[d.Index] {
			return nil, true, fmt.Errorf("embedding response has an invalid or repeated index %d", d.Index)
		}
		if s.Dimensions > 0 && len(d.Embedding) != s.Dimensions {
			return nil, false, fmt.Errorf("embedding has %d dims, expected %d", len(d.Embedding), s.Dimensions)
		}
		seen[d.Index] = true
		out[d.Index] = d.Embedding
	}
	return out, false, nil
}

func searchCollection(collection string, vec []float32, limit int) ([]retrievalHit, error) {
	data, err := auditRequest(http.MethodPost, "/collections/"+collection+"/points/search", map[string]any{
		"vector":       vec,
		"limit":        limit,
		"with_payload": true,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Result []struct {
			ID      any            `json:"id"`
			Score   float64        `json:"score"`
			Payload map[string]any `json:"payload"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("search parse: %w", err)
	}
	hits := make([]retrievalHit, 0, len(res.Result))
	for _, r := range res.Result {
		hits = append(hits, retrievalHit{
			ID:     formatPointID(r.ID),
			Score:  r.Score,
			Source: stringField(r.Payload, "source"),
			Text:   stringField(r.Payload, "text"),
		})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits, nil
}

func renderRetrievalReport(r *retrievalReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Retrieval check: `%s`\n\n", r.Collection)
	fmt.Fprintf(&b, "- Generated: %s\n", r.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "- Query space: `%s`\n", r.Space)
	fmt.Fprintf(&b, "- Corpus points: %d\n", r.CorpusPoints)
	fmt.Fprintf(&b, "- Queries: %d (%d positive, %d negative), top-%d\n\n", r.Queries, r.Positives, r.Negatives, r.Top)

	fmt.Fprintf(&b, "| Query | Kind | Result | Top source | Top score |\n|---|---|---|---|---|\n")
	for _, q := range r.Results {
		outcome := ""
		switch q.Kind {
		case "positive":
			if q.HitRank > 0 {
				outcome = fmt.Sprintf("hit @%d", q.HitRank)
			} else {
				outcome = "miss"
			}
		case "negative":
			if q.NegativeOK {
				outcome = "pass"
			} else {
				outcome = "too similar"
			}
		}
		if q.Error != "" {
			outcome = "error: " + truncate(q.Error, 60)
		}
		qtext := q.Query
		if len(qtext) > 60 {
			qtext = qtext[:57] + "..."
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %.3f |\n",
			qtext, q.Kind, outcome, orUnknown(truncate(q.TopSource, 40)), q.TopScore)
	}
	b.WriteString("\n")

	if r.Positives > 0 {
		fmt.Fprintf(&b, "**Positive queries:** %d/%d hit (hit-rate %.2f), MRR %.2f\n",
			r.Hits, r.Positives, r.HitRate, r.MRR)
	}
	if r.Negatives > 0 {
		fmt.Fprintf(&b, "**Negative queries:** %d/%d below %.2f (max score %.3f)\n",
			r.NegativePass, r.Negatives, r.NegativeThreshold, r.NegativeMax)
	}
	if r.Positives > 0 && r.Negatives > 0 {
		fmt.Fprintf(&b, "**Separation:** weakest positive top score %.3f vs strongest negative %.3f (margin %+.3f)\n",
			r.PositiveMinTop, r.NegativeMax, r.SeparationMargin)
	}
	b.WriteString("\n## Limits\n\n")
	b.WriteString("- The query set is hand-written for this check. Hit-rate and MRR describe these queries, not the corpus.\n")
	fmt.Fprintf(&b, "- A positive hit means an expected source substring appeared in the top %d; it does not prove the passage answers the question.\n", r.Top)
	fmt.Fprintf(&b, "- Negatives pass by score threshold (%.2f), which is a chosen bound, not ground truth. Absolute cosine values are model-specific; the separation margin above is the more portable signal.\n", r.NegativeThreshold)
	b.WriteString("- Self-matching passages (stored text identical to the query) are excluded; they prove storage, not retrieval.\n")
	b.WriteString("- No claim is made about coverage outside this query set or about sources that never appear.\n")
	if len(r.Warnings) > 0 {
		b.WriteString("\n## Warnings\n\n")
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "- %s\n", w)
		}
	}
	return b.String()
}

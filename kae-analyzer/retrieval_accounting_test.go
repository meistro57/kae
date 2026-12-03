package main

import (
	"errors"
	"strings"
	"testing"
)

// Regression tests for the retrieval benchmark accounting defects found in
// live testing. A failed search used to skip the positive/negative counters
// entirely, so a query that never ran disappeared from the denominator and the
// reported hit rate could only go up.

func TestRunRetrievalCheckCountsFailedQueriesInDenominators(t *testing.T) {
	queries := []retrievalQuery{
		{Query: "good positive", Kind: "positive", ExpectedSources: []string{"alpha.org"}},
		{Query: "failed positive", Kind: "positive", ExpectedSources: []string{"alpha.org"}},
	}

	report, err := runRetrievalCheck("kae_chunks", queries, 5, 0.5, retrievalDeps{
		CorpusPoints: 10,
		Space:        "test:4:Cosine:v1",
		Embed:        func(texts []string) ([][]float32, error) { return [][]float32{{1}, {2}}, nil },
		Search: func(vec []float32, limit int) ([]retrievalHit, error) {
			if vec[0] == 1 {
				return []retrievalHit{{Source: "alpha.org", Score: 0.9}}, nil
			}
			return nil, errors.New("search backend unavailable")
		},
	})
	if err != nil {
		t.Fatalf("runRetrievalCheck: %v", err)
	}

	if report.Positives != 2 {
		t.Fatalf("positives = %d, want 2 (a failed query still belongs in the denominator)", report.Positives)
	}
	if report.Hits != 1 {
		t.Fatalf("hits = %d, want 1", report.Hits)
	}
	if report.HitRate != 0.5 {
		t.Fatalf("hit rate = %v, want 0.5; a failed query must not inflate it", report.HitRate)
	}
	if report.ExecutionFailures != 1 {
		t.Fatalf("execution failures = %d, want 1", report.ExecutionFailures)
	}
	if report.PositivesExecuted != 1 {
		t.Fatalf("executed positives = %d, want 1", report.PositivesExecuted)
	}
}

func TestRunRetrievalCheckFailedNegativeStaysInDenominator(t *testing.T) {
	queries := []retrievalQuery{
		{Query: "failed negative", Kind: "negative"},
		{Query: "passing negative", Kind: "negative"},
	}

	report, err := runRetrievalCheck("kae_chunks", queries, 5, 0.5, retrievalDeps{
		CorpusPoints: 10,
		Space:        "test:4:Cosine:v1",
		Embed:        func(texts []string) ([][]float32, error) { return [][]float32{{1}, {2}}, nil },
		Search: func(vec []float32, limit int) ([]retrievalHit, error) {
			if vec[0] == 1 {
				return nil, errors.New("search backend unavailable")
			}
			return []retrievalHit{{Source: "unrelated.org", Score: 0.1}}, nil
		},
	})
	if err != nil {
		t.Fatalf("runRetrievalCheck: %v", err)
	}

	if report.Negatives != 2 {
		t.Fatalf("negatives = %d, want 2", report.Negatives)
	}
	if report.NegativePass != 1 {
		t.Fatalf("negative passes = %d, want 1", report.NegativePass)
	}
	if report.NegativePassRate != 0.5 {
		t.Fatalf("negative pass rate = %v, want 0.5", report.NegativePassRate)
	}
	if report.ExecutionFailures != 1 {
		t.Fatalf("execution failures = %d, want 1", report.ExecutionFailures)
	}
}

// An empty search result is not evidence that unrelated text scored low. It is
// no evidence at all, so it must not be reported as a negative pass.
func TestRunRetrievalCheckEmptyNegativeIsNotAPass(t *testing.T) {
	report, err := runRetrievalCheck("kae_chunks", []retrievalQuery{{Query: "q", Kind: "negative"}},
		5, 0.5, retrievalDeps{
			CorpusPoints: 10,
			Space:        "test:4:Cosine:v1",
			Embed:        func(texts []string) ([][]float32, error) { return [][]float32{{1}}, nil },
			Search:       func(vec []float32, limit int) ([]retrievalHit, error) { return nil, nil },
		})
	if err != nil {
		t.Fatalf("runRetrievalCheck: %v", err)
	}

	if report.NegativePass != 0 {
		t.Fatalf("empty result counted as a negative pass (%d)", report.NegativePass)
	}
	if !report.Results[0].EmptyResult {
		t.Fatal("empty result was not recorded on the query")
	}
	found := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "no usable results") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings do not flag the empty result: %v", report.Warnings)
	}
}

// A negative query whose only hits were the query text itself proves storage,
// not precision. Excluding the self-match leaves no evidence to pass on.
func TestRunRetrievalCheckSelfMatchOnlyNegativeIsNotAPass(t *testing.T) {
	report, err := runRetrievalCheck("kae_chunks",
		[]retrievalQuery{{Query: "stored passage", Kind: "negative"}}, 5, 0.5, retrievalDeps{
			CorpusPoints: 10,
			Space:        "test:4:Cosine:v1",
			Embed:        func(texts []string) ([][]float32, error) { return [][]float32{{1}}, nil },
			Search: func(vec []float32, limit int) ([]retrievalHit, error) {
				return []retrievalHit{{Text: "stored passage", Source: "s", Score: 0.99}}, nil
			},
		})
	if err != nil {
		t.Fatalf("runRetrievalCheck: %v", err)
	}

	if report.NegativePass != 0 {
		t.Fatalf("self-match-only result counted as a negative pass (%d)", report.NegativePass)
	}
	if !report.Results[0].SelfMatch {
		t.Fatal("self-match was not recorded")
	}
}

// Execution failures must be reported as such, not counted as retrieval misses.
func TestRunRetrievalCheckSeparatesExecutionFailuresFromMisses(t *testing.T) {
	report, err := runRetrievalCheck("kae_chunks", []retrievalQuery{
		{Query: "failed", Kind: "positive", ExpectedSources: []string{"a"}},
		{Query: "miss", Kind: "positive", ExpectedSources: []string{"never.example"}},
	}, 5, 0.5, retrievalDeps{
		CorpusPoints: 10,
		Space:        "test:4:Cosine:v1",
		Embed:        func(texts []string) ([][]float32, error) { return [][]float32{{1}, {2}}, nil },
		Search: func(vec []float32, limit int) ([]retrievalHit, error) {
			if vec[0] == 1 {
				return nil, errors.New("boom")
			}
			return []retrievalHit{{Source: "other.org", Score: 0.4}}, nil
		},
	})
	if err != nil {
		t.Fatalf("runRetrievalCheck: %v", err)
	}

	if report.ExecutionFailures != 1 {
		t.Fatalf("execution failures = %d, want 1", report.ExecutionFailures)
	}
	if report.PositivesExecuted != 1 {
		t.Fatalf("executed positives = %d, want 1", report.PositivesExecuted)
	}
	md := renderRetrievalReport(report)
	if !strings.Contains(md, "execution failure") {
		t.Fatalf("report does not mention execution failures:\n%s", md)
	}
}

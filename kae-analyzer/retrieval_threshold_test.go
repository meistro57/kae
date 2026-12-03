package main

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveNegativeThresholdPrecedence(t *testing.T) {
	t.Setenv("RETRIEVAL_NEGATIVE_THRESHOLD", "")

	got, source := resolveNegativeThreshold("google/gemini-embedding-2", 0.61)
	if got != 0.61 || source != "explicit flag" {
		t.Fatalf("explicit flag: got %.2f (%s)", got, source)
	}

	got, source = resolveNegativeThreshold("google/gemini-embedding-2", 0)
	if got != 0.70 || source != "provisional model default" {
		t.Fatalf("model default: got %.2f (%s)", got, source)
	}

	got, source = resolveNegativeThreshold("some/other-model", 0)
	if got != retrievalGenericNegThreshold || source != "generic default" {
		t.Fatalf("generic default: got %.2f (%s)", got, source)
	}

	t.Setenv("RETRIEVAL_NEGATIVE_THRESHOLD", "0.66")
	got, source = resolveNegativeThreshold("google/gemini-embedding-2", 0)
	if got != 0.66 || source != "environment (RETRIEVAL_NEGATIVE_THRESHOLD)" {
		t.Fatalf("environment: got %.2f (%s)", got, source)
	}
}

func TestResolveNegativeThresholdIgnoresInvalidEnvironment(t *testing.T) {
	for _, raw := range []string{"nonsense", "0", "1.5", "-0.2"} {
		t.Setenv("RETRIEVAL_NEGATIVE_THRESHOLD", raw)
		got, source := resolveNegativeThreshold("some/other-model", 0)
		if got != retrievalGenericNegThreshold {
			t.Fatalf("invalid env %q produced %.2f (%s)", raw, got, source)
		}
	}
}

func TestModelOfSpace(t *testing.T) {
	cases := map[string]string{
		"google/gemini-embedding-2:3072:Cosine:v1":     "google/gemini-embedding-2",
		"openai/text-embedding-3-small:1536:Cosine:v1": "openai/text-embedding-3-small",
		"plain-model": "plain-model",
	}
	for space, want := range cases {
		if got := modelOfSpace(space); got != want {
			t.Fatalf("modelOfSpace(%q) = %q, want %q", space, got, want)
		}
	}
}

func TestChooseThresholdSeparatesObservedScores(t *testing.T) {
	// Values from the live Gemini Embedding 2 check: four positives at rank 1,
	// weakest 0.785; strongest negative 0.565.
	pos := []float64{0.785, 0.81, 0.84, 0.87}
	neg := []float64{0.565, 0.41, 0.30}

	got, keptAll, err := chooseThreshold(pos, neg)
	if err != nil {
		t.Fatalf("chooseThreshold: %v", err)
	}
	if !keptAll {
		t.Fatal("a threshold between 0.565 and 0.785 should keep every positive")
	}
	if got <= 0.565 || got > 0.785 {
		t.Fatalf("threshold %.3f is not inside the observed gap (0.565, 0.785]", got)
	}
	// The boundary should sit near the middle of the gap (0.675), not next to
	// an arbitrary example, and repeated calls must agree.
	if math.Abs(got-0.675) > 1e-9 {
		t.Fatalf("threshold %.3f is not the gap midpoint 0.675", got)
	}
	for i := 0; i < 20; i++ {
		again, _, err := chooseThreshold(pos, neg)
		if err != nil || again != got {
			t.Fatalf("chooseThreshold is not deterministic: %.3f vs %.3f (%v)", got, again, err)
		}
	}
}

func TestChooseThresholdNeedsBothKinds(t *testing.T) {
	if _, _, err := chooseThreshold([]float64{0.8}, nil); err == nil {
		t.Fatal("calibration without negatives must fail")
	}
	if _, _, err := chooseThreshold(nil, []float64{0.4}); err == nil {
		t.Fatal("calibration without positives must fail")
	}
}

func TestCollectQueryScoresKeepsFailuresInCounts(t *testing.T) {
	pos, neg, failures, empty, err := collectQueryScores([]retrievalQuery{
		{Query: "p", Kind: "positive", ExpectedSources: []string{"a"}},
		{Query: "n", Kind: "negative"},
		{Query: "broken", Kind: "negative"},
	}, 5, retrievalDeps{
		CorpusPoints: 10,
		Embed:        func(texts []string) ([][]float32, error) { return [][]float32{{1}, {2}, {3}}, nil },
		Search: func(vec []float32, limit int) ([]retrievalHit, error) {
			switch vec[0] {
			case 1:
				return []retrievalHit{{Source: "a", Score: 0.8}}, nil
			case 2:
				return []retrievalHit{{Source: "x", Score: 0.2}}, nil
			default:
				return nil, errors.New("boom")
			}
		},
	})
	if err != nil {
		t.Fatalf("collectQueryScores: %v", err)
	}
	if failures != 1 || empty != 0 {
		t.Fatalf("failures=%d empty=%d", failures, empty)
	}
	if len(pos) != 1 || len(neg) != 1 {
		t.Fatalf("scores pos=%v neg=%v", pos, neg)
	}
	if math.Abs(pos[0]-0.8) > 1e-9 || math.Abs(neg[0]-0.2) > 1e-9 {
		t.Fatalf("scores pos=%v neg=%v", pos, neg)
	}
}

func TestRetrievalSetsAreIndependent(t *testing.T) {
	calPath := filepath.Join("testdata", "retrieval", "calibration.json")
	valPath := filepath.Join("testdata", "retrieval", "validation.json")

	if _, err := os.Stat(calPath); err != nil {
		t.Fatalf("calibration set missing: %v", err)
	}
	if _, err := os.Stat(valPath); err != nil {
		t.Fatalf("validation set missing: %v", err)
	}
	if sameFile(calPath, valPath) {
		t.Fatal("calibration and validation must be independent files")
	}

	cal, err := loadRetrievalQueries(calPath)
	if err != nil {
		t.Fatalf("calibration set: %v", err)
	}
	val, err := loadRetrievalQueries(valPath)
	if err != nil {
		t.Fatalf("validation set: %v", err)
	}

	seen := map[string]bool{}
	for _, q := range cal {
		seen[q.Query] = true
	}
	for _, q := range val {
		if seen[q.Query] {
			t.Fatalf("query %q appears in both calibration and validation sets; tuning and evaluation must not share examples", q.Query)
		}
	}

	assertKinds := func(name string, list []retrievalQuery) {
		pos, neg := 0, 0
		for _, q := range list {
			switch q.Kind {
			case "positive":
				pos++
			case "negative":
				neg++
			}
		}
		if pos < 3 || neg < 3 {
			t.Fatalf("%s has %d positives and %d negatives; need at least 3 of each", name, pos, neg)
		}
	}
	assertKinds("calibration", cal)
	assertKinds("validation", val)
}

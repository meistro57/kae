package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// Threshold calibration for one embedding model and one corpus.
//
// Tuning and evaluation must not use the same examples: a threshold chosen by
// looking at a score set will always look good on that set. This command
// measures scores on a calibration set, chooses a threshold, and then reports
// what that threshold does on a separate validation set. It refuses to run when
// both paths point at the same file.

type calibrationSummary struct {
	Set               string   `json:"set"`
	Queries           int      `json:"queries"`
	Positives         int      `json:"positives"`
	Negatives         int      `json:"negatives"`
	ExecutionFailures int      `json:"execution_failures"`
	EmptyResults      int      `json:"empty_results"`
	PositiveMinTop    float64  `json:"positive_min_top_score"`
	NegativeMax       float64  `json:"negative_max_score"`
	SeparationMargin  float64  `json:"separation_margin"`
	Notes             []string `json:"notes"`
}

type calibrationReport struct {
	Collection       string             `json:"collection"`
	Model            string             `json:"model"`
	Space            string             `json:"space"`
	CalibrationSet   string             `json:"calibration_set"`
	ValidationSet    string             `json:"validation_set"`
	ChosenThreshold  float64            `json:"chosen_threshold"`
	AllPositivesKept bool               `json:"all_positives_kept"`
	Calibration      calibrationSummary `json:"calibration_scores"`
	Validation       *retrievalReport   `json:"validation"`
	Warnings         []string           `json:"warnings"`
	GeneratedAt      time.Time          `json:"generated_at"`
}

func retrievalCalibrateCmd() *cobra.Command {
	var (
		collectionName  string
		calibrationPath string
		validationPath  string
		top             int
		out             string
		asJSON          bool
	)
	cmd := &cobra.Command{
		Use:   "retrieval-calibrate",
		Short: "Choose a negative threshold on one set and evaluate it on another",
		Long: `Measure query scores on a calibration set, choose a model-appropriate
negative threshold, and report how it performs on an independent validation set.

The two sets must be different files. Choosing a threshold and reporting its
quality on the same examples is circular; this command refuses to do it.

The threshold only classifies negatives. Positive queries are still scored by
whether an expected source appears in the top results. A calibration set needs
both kinds, including semantically related but unsupported questions, near
misses and obvious counterexamples.`,
		Example: `  kae-analyzer retrieval-calibrate \
    --calibration testdata/retrieval/calibration.json \
    --validation testdata/retrieval/validation.json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if calibrationPath == "" || validationPath == "" {
				return fmt.Errorf("--calibration and --validation are both required")
			}
			if sameFile(calibrationPath, validationPath) {
				return fmt.Errorf("calibration and validation must be different files; " +
					"tuning and evaluating on the same examples is not a validation")
			}

			calibrationQueries, err := loadRetrievalQueries(calibrationPath)
			if err != nil {
				return fmt.Errorf("calibration set: %w", err)
			}
			validationQueries, err := loadRetrievalQueries(validationPath)
			if err != nil {
				return fmt.Errorf("validation set: %w", err)
			}

			space := loadEmbedSpace()
			if err := ensureCollectionMatchesSpace(collectionName, space); err != nil {
				return err
			}
			points, err := auditCount(collectionName)
			if err != nil {
				return err
			}
			if points == 0 {
				return fmt.Errorf("collection %q has 0 points; a calibration needs data (ingest first)", collectionName)
			}

			deps := retrievalDeps{
				CorpusPoints: points,
				Model:        space.Model,
				Space:        space.String(),
				Embed:        space.embed,
				Search: func(vec []float32, limit int) ([]retrievalHit, error) {
					return searchCollection(collectionName, vec, limit)
				},
			}

			posTops, negTops, failures, empty, err := collectQueryScores(calibrationQueries, top, deps)
			if err != nil {
				return err
			}
			threshold, keptAll, err := chooseThreshold(posTops, negTops)
			if err != nil {
				return fmt.Errorf("calibration set: %w", err)
			}

			validationDeps := deps
			validationDeps.ThresholdSource = "calibration on " + filepath.Base(calibrationPath)
			validationDeps.ThresholdValidated = true
			validation, err := runRetrievalCheck(collectionName, validationQueries, top, threshold, validationDeps)
			if err != nil {
				return fmt.Errorf("validation set: %w", err)
			}

			summary := calibrationSummary{
				Set:               calibrationPath,
				Queries:           len(calibrationQueries),
				Positives:         len(posTops),
				Negatives:         len(negTops),
				ExecutionFailures: failures,
				EmptyResults:      empty,
				PositiveMinTop:    minFloat(posTops),
				NegativeMax:       maxFloat(negTops),
				SeparationMargin:  minFloat(posTops) - maxFloat(negTops),
			}
			if summary.Positives > 0 && summary.Negatives > 0 {
				summary.Notes = append(summary.Notes,
					"the threshold is a boundary inside this set's observed gap, not a property of the model")
			}

			report := &calibrationReport{
				Collection:       collectionName,
				Model:            space.Model,
				Space:            space.String(),
				CalibrationSet:   calibrationPath,
				ValidationSet:    validationPath,
				ChosenThreshold:  threshold,
				AllPositivesKept: keptAll,
				Calibration:      summary,
				Validation:       validation,
				GeneratedAt:      time.Now().UTC(),
			}
			if failures > 0 || empty > 0 {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"calibration set had %d execution failures and %d empty results; "+
						"the scores it contributed are incomplete", failures, empty))
			}
			if !keptAll {
				report.Warnings = append(report.Warnings,
					"no threshold kept every positive query above itself; the chosen value trades recall for precision")
			}
			if validation.PositivesExecuted > 0 && validation.NegativesExecuted > 0 &&
				validation.SeparationMargin < 0 {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"validation shows score overlap: the weakest positive top score (%.3f) is below the "+
						"strongest negative (%.3f). No single threshold separates these examples, so the "+
						"threshold classifies negatives but does not establish relevance",
					validation.PositiveMinTop, validation.NegativeMax))
			}
			report.Warnings = append(report.Warnings,
				"one calibration/validation pair is not statistical evidence; collect more independent examples before treating this threshold as general")

			var body string
			if asJSON {
				b, err := json.MarshalIndent(report, "", "  ")
				if err != nil {
					return err
				}
				body = string(b) + "\n"
			} else {
				body = renderCalibrationReport(report)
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
	cmd.Flags().StringVar(&collectionName, "collection", "kae_chunks", "collection to calibrate against")
	cmd.Flags().StringVar(&calibrationPath, "calibration", "", "calibration query set (required)")
	cmd.Flags().StringVar(&validationPath, "validation", "", "independent validation query set (required)")
	cmd.Flags().IntVar(&top, "top", retrievalDefaultTop, "results to inspect per query")
	cmd.Flags().StringVar(&out, "out", "", "write the report to a file instead of stdout")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit JSON instead of markdown")
	return cmd
}

// collectQueryScores returns the top score of each executed query, split by
// kind. Failed and empty queries are counted, not silently dropped.
func collectQueryScores(queries []retrievalQuery, top int, deps retrievalDeps) (posTops, negTops []float64, failures, empty int, err error) {
	if top <= 0 {
		return nil, nil, 0, 0, fmt.Errorf("--top must be positive")
	}
	if deps.Embed == nil || deps.Search == nil {
		return nil, nil, 0, 0, fmt.Errorf("calibration is missing an embedder or searcher")
	}
	texts := make([]string, len(queries))
	for i, q := range queries {
		texts[i] = q.Query
	}
	vecs, err := deps.Embed(texts)
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("embedding queries: %w", err)
	}
	if len(vecs) != len(queries) {
		return nil, nil, 0, 0, fmt.Errorf("embedded %d queries, expected %d", len(vecs), len(queries))
	}
	for i, q := range queries {
		hits, err := deps.Search(vecs[i], top)
		if err != nil {
			failures++
			continue
		}
		hits, _ = dropSelfMatches(hits, q.Query)
		if len(hits) == 0 {
			empty++
			continue
		}
		switch q.Kind {
		case "positive":
			posTops = append(posTops, hits[0].Score)
		case "negative":
			negTops = append(negTops, hits[0].Score)
		}
	}
	return posTops, negTops, failures, empty, nil
}

func sameFile(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil && absA == absB {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

func minFloat(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	m := v[0]
	for _, x := range v[1:] {
		if x < m {
			m = x
		}
	}
	return m
}

func maxFloat(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	m := v[0]
	for _, x := range v[1:] {
		if x > m {
			m = x
		}
	}
	return m
}

func renderCalibrationReport(r *calibrationReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Retrieval threshold calibration: `%s`\n\n", r.Collection)
	fmt.Fprintf(&b, "- Generated: %s\n", r.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "- Query space: `%s`\n", r.Space)
	fmt.Fprintf(&b, "- Calibration set: `%s`\n", r.CalibrationSet)
	fmt.Fprintf(&b, "- Validation set: `%s`\n", r.ValidationSet)
	fmt.Fprintf(&b, "- Chosen negative threshold: **%.3f**\n", r.ChosenThreshold)
	fmt.Fprintf(&b, "- Every calibration positive kept above the threshold: %v\n\n", r.AllPositivesKept)

	fmt.Fprintf(&b, "## Calibration scores\n\n")
	fmt.Fprintf(&b, "- Queries: %d (%d positive scores, %d negative scores)\n",
		r.Calibration.Queries, r.Calibration.Positives, r.Calibration.Negatives)
	fmt.Fprintf(&b, "- Execution failures: %d, empty results: %d\n",
		r.Calibration.ExecutionFailures, r.Calibration.EmptyResults)
	fmt.Fprintf(&b, "- Weakest positive top score: %.3f\n", r.Calibration.PositiveMinTop)
	fmt.Fprintf(&b, "- Strongest negative top score: %.3f\n", r.Calibration.NegativeMax)
	fmt.Fprintf(&b, "- Separation margin: %+.3f\n\n", r.Calibration.SeparationMargin)
	for _, n := range r.Calibration.Notes {
		fmt.Fprintf(&b, "- %s\n", n)
	}

	b.WriteString("\n## Validation result (independent set)\n\n")
	v := r.Validation
	fmt.Fprintf(&b, "- Queries: %d (%d positive, %d negative), top-%d\n",
		v.Queries, v.Positives, v.Negatives, v.Top)
	fmt.Fprintf(&b, "- Execution failures: %d\n", v.ExecutionFailures)
	if v.Positives > 0 {
		fmt.Fprintf(&b, "- Positive hit rate: %d/%d (%.2f), MRR %.2f\n",
			v.Hits, v.Positives, v.HitRate, v.MRR)
	}
	if v.Negatives > 0 {
		fmt.Fprintf(&b, "- Negative pass rate: %d/%d (%.2f) below %.3f\n",
			v.NegativePass, v.Negatives, v.NegativePassRate, v.NegativeThreshold)
	}
	fmt.Fprintf(&b, "- Separation: weakest positive %.3f vs strongest negative %.3f (margin %+.3f)\n",
		v.PositiveMinTop, v.NegativeMax, v.SeparationMargin)

	b.WriteString("\n## Limits\n\n")
	b.WriteString("- The threshold is chosen from one calibration set and shown on one validation set. That is evidence for this corpus and model, not a universal constant.\n")
	b.WriteString("- The threshold classifies negatives only. A positive query is still scored by whether an expected source appears in the top results.\n")
	b.WriteString("- Absolute cosine values differ by model; a threshold must be recalibrated when the embedding model changes.\n")
	if len(r.Warnings) > 0 {
		b.WriteString("\n## Warnings\n\n")
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "- %s\n", w)
		}
	}
	return b.String()
}

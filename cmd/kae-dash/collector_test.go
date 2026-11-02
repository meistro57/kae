package main

import (
	"testing"
	"time"
)

func TestRunStart(t *testing.T) {
	want := time.Unix(1700000000, 0)
	if got := runStart("run_1700000000"); !got.Equal(want) {
		t.Fatalf("runStart = %v, want %v", got, want)
	}
	if got := runStart("not-a-run"); !got.IsZero() {
		t.Fatalf("runStart invalid = %v, want zero", got)
	}
}

func TestMatchRunToProcessByStartTime(t *testing.T) {
	base := time.Unix(1700000000, 0)
	aggs := map[string]*runAgg{
		"run_a": {ID: "run_a", Started: base},
		"run_b": {ID: "run_b", Started: base.Add(10 * time.Minute)},
	}

	early := &procInfo{StartedAt: base.Add(2 * time.Minute)}
	if got := matchRunToProcess(early, aggs); got != "run_a" {
		t.Fatalf("early proc matched %q, want run_a", got)
	}

	late := &procInfo{StartedAt: base.Add(11 * time.Minute)}
	if got := matchRunToProcess(late, aggs); got != "run_b" {
		t.Fatalf("late proc matched %q, want run_b", got)
	}
}

func TestMatchRunToProcessFallsBackToLatestRun(t *testing.T) {
	base := time.Unix(1700000000, 0)
	aggs := map[string]*runAgg{
		"run_a": {ID: "run_a", Started: base},
		"run_b": {ID: "run_b", Started: base.Add(10 * time.Minute)},
	}
	farProc := &procInfo{StartedAt: base.Add(48 * time.Hour)}
	if got := matchRunToProcess(farProc, aggs); got != "run_b" {
		t.Fatalf("fallback matched %q, want latest run_b", got)
	}
}

func TestRunSeedPrecedence(t *testing.T) {
	proc := &procInfo{Args: []string{"kae", "--seed", "quantum gravity"}}
	agg := &runAgg{TopicCount: map[string]int{"ingested": 5}}
	seed, source := runSeed(agg, proc)
	if seed != "quantum gravity" || source != "process args" {
		t.Fatalf("seed = (%q, %q), want process args", seed, source)
	}

	proc = &procInfo{Args: []string{"kae", "--seed=causal emergence"}}
	seed, source = runSeed(agg, proc)
	if seed != "causal emergence" || source != "process args" {
		t.Fatalf("seed = (%q, %q), want --seed=value", seed, source)
	}

	agg = &runAgg{TopicCount: map[string]int{"a": 2, "b": 4}}
	seed, source = runSeed(agg, nil)
	if seed != "b" || source != "ingested topics" {
		t.Fatalf("seed = (%q, %q), want top topic", seed, source)
	}

	seed, source = runSeed(&runAgg{}, nil)
	if seed != "(autonomous)" || source != "no topic yet" {
		t.Fatalf("seed = (%q, %q), want autonomous", seed, source)
	}
}

func TestApplyReportFallbackReconstructsFinishedRun(t *testing.T) {
	base := time.Unix(1700000000, 0)
	view := &RunView{
		Seed:       "(autonomous)",
		SeedSource: "no topic yet",
		StartedAt:  base,
		Cycle:      5,
		Active:     false,
	}
	reports := []ReportSummary{{
		File:     "report_causal_emergence_20260101_120000.md",
		Seed:     "causal emergence",
		Modified: base.Add(10 * time.Minute),
		Cycles:   5,
		Edges:    31,
	}}

	applyReportFallback(view, reports, base.Add(time.Hour))

	if view.Seed != "causal emergence" || view.SeedSource != "report filename" {
		t.Fatalf("seed = (%q, %q), want report filename", view.Seed, view.SeedSource)
	}
	if view.Edges != 31 {
		t.Fatalf("edges = %d, want 31", view.Edges)
	}
	if view.ElapsedSec != 600 {
		t.Fatalf("elapsed = %v, want 600", view.ElapsedSec)
	}
}

func TestReportForRunPrefersMatchingCycleCount(t *testing.T) {
	base := time.Unix(1700000000, 0)
	view := &RunView{StartedAt: base, Cycle: 5}
	reports := []ReportSummary{
		{File: "a.md", Modified: base.Add(20 * time.Minute), Cycles: 12},
		{File: "b.md", Modified: base.Add(9 * time.Minute), Cycles: 5},
	}
	best := reportForRun(view, reports)
	if best == nil || best.File != "b.md" {
		t.Fatalf("reportForRun = %+v, want b.md", best)
	}
}

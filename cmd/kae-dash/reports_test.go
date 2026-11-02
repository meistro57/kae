package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleReport = `# KAE Report

## Cycle 1 — 12:00:00
**Graph:** Nodes: 10 | Edges: 4 | Anomalies: 1

**Emergent concepts:**
- alpha (weight: 1.0)

## Cycle 3 — 12:10:00
**Graph:** Nodes: 19 | Edges: 9 | Anomalies: 2

**Emergent concepts:**
- beta (weight: 2.0)
`

func TestParseReportSummary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report_causal_emergence_20260101_120000.md")
	if err := os.WriteFile(path, []byte(sampleReport), 0o644); err != nil {
		t.Fatal(err)
	}

	summary := parseReportSummary(path, "causal_emergence")
	if summary.Cycles != 2 {
		t.Fatalf("cycles = %d, want 2", summary.Cycles)
	}
	if summary.Nodes != 19 || summary.Edges != 9 || summary.Anomalies != 2 {
		t.Fatalf("counts = (%d, %d, %d), want (19, 9, 2)",
			summary.Nodes, summary.Edges, summary.Anomalies)
	}
	if summary.Seed != "causal emergence" {
		t.Fatalf("seed = %q, want causal emergence", summary.Seed)
	}
}

func TestParseReportSummaryIgnoresEmptyReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report_empty_20260101_120000.md")
	if err := os.WriteFile(path, []byte("no cycles here"), 0o644); err != nil {
		t.Fatal(err)
	}
	summary := parseReportSummary(path, "empty")
	if summary.Cycles != 0 || summary.Nodes != 0 {
		t.Fatalf("expected zero summary, got %+v", summary)
	}
}

func TestScanReportsUsesFilenameSeedAndCache(t *testing.T) {
	dir := t.TempDir()
	name := "report_causal_emergence_20260101_120000.md"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(sampleReport), 0o644); err != nil {
		t.Fatal(err)
	}

	cache := map[string]reportCacheEntry{}
	first := scanReports(dir, cache)
	if len(first) != 1 {
		t.Fatalf("reports = %d, want 1", len(first))
	}
	if first[0].Seed != "causal emergence" {
		t.Fatalf("seed = %q, want causal emergence", first[0].Seed)
	}
	if first[0].Cycles != 2 {
		t.Fatalf("cycles = %d, want 2", first[0].Cycles)
	}

	second := scanReports(dir, cache)
	if len(second) != 1 || second[0].File != first[0].File {
		t.Fatalf("cached scan mismatch: %+v", second)
	}
}

func TestReadReportRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	if _, err := readReport(dir, "../secret.md"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if _, err := readReport(dir, "notes.md"); err == nil {
		t.Fatal("expected non-report name rejection")
	}
	if _, err := readReport(dir, "report_missing.md"); err == nil {
		t.Fatal("expected missing report error")
	}
}

func TestReadReportReturnsContent(t *testing.T) {
	dir := t.TempDir()
	name := "report_demo_20260101_120000.md"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(sampleReport), 0o644); err != nil {
		t.Fatal(err)
	}
	text, err := readReport(dir, name)
	if err != nil {
		t.Fatalf("readReport: %v", err)
	}
	if !strings.Contains(text, "## Cycle 3") {
		t.Fatalf("report content missing: %q", text)
	}
}

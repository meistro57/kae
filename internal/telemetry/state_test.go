package telemetry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteReadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "live.json")
	want := State{
		RunID:      "run_123",
		Phase:      "THINKING",
		Focus:      "causal emergence",
		Cycle:      4,
		Nodes:      15,
		Edges:      31,
		Anomalies:  3,
		Sources:    92,
		TopNodes:   []string{"a", "b"},
		TopWeights: []float64{1.5, 0.5},
		MaxCycles:  12,
		Stable:     false,
		Thinking:   "reasoning",
		Output:     "output",
		Report:     "## Cycle 4",
	}

	if err := Write(path, want); err != nil {
		t.Fatalf("write: %v", err)
	}

	got, err := Read(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got.RunID != want.RunID || got.Phase != want.Phase || got.Cycle != want.Cycle {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	if got.Thinking != want.Thinking || got.Report != want.Report {
		t.Fatalf("text mismatch: %+v", got)
	}
	if got.GeneratedAt.IsZero() {
		t.Fatal("GeneratedAt was not populated")
	}
	if time.Since(got.GeneratedAt) > time.Minute {
		t.Fatalf("GeneratedAt too old: %v", got.GeneratedAt)
	}
}

func TestWriteReplacesAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "live.json")

	if err := Write(path, State{Phase: "FIRST"}); err != nil {
		t.Fatalf("write first: %v", err)
	}
	if err := Write(path, State{Phase: "SECOND"}); err != nil {
		t.Fatalf("write second: %v", err)
	}

	got, err := Read(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got.Phase != "SECOND" {
		t.Fatalf("phase = %q, want SECOND", got.Phase)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary file was left behind: %v", err)
	}
}

func TestReadMissingFile(t *testing.T) {
	_, err := Read(filepath.Join(t.TempDir(), "missing.json"))
	if !os.IsNotExist(err) {
		t.Fatalf("err = %v, want not-exist", err)
	}
}

func TestWritePreservesGeneratedAt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live.json")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := Write(path, State{GeneratedAt: when}); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := Read(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !got.GeneratedAt.Equal(when) {
		t.Fatalf("GeneratedAt = %v, want %v", got.GeneratedAt, when)
	}
}

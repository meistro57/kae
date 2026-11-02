package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/meistro57/kae/internal/config"
	"github.com/meistro57/kae/internal/graph"
	"github.com/meistro57/kae/internal/telemetry"
)

func TestTelemetryLoopWritesSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "live.json")
	eng := &Engine{
		cfg:      &config.Config{MaxCycles: 7},
		graph:    graph.New(),
		events:   make(chan Event, 1),
		liveCh:   make(chan Event, 8),
		livePath: path,
		runID:    "run_test",
	}
	go eng.telemetryLoop()

	eng.emit(Event{Phase: PhaseThink, Focus: "causal emergence", ThinkChunk: "reasoning about sources"})
	eng.emit(Event{Phase: PhaseReport, ReportLine: "## Cycle 1\n"})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state, err := telemetry.Read(path)
		if err == nil && state.Thinking != "" {
			if state.RunID != "run_test" {
				t.Fatalf("run id = %q", state.RunID)
			}
			if state.Phase != string(PhaseReport) {
				t.Fatalf("phase = %q", state.Phase)
			}
			if state.Thinking != "reasoning about sources" {
				t.Fatalf("thinking = %q", state.Thinking)
			}
			if state.MaxCycles != 7 {
				t.Fatalf("max cycles = %d", state.MaxCycles)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	t.Fatal("telemetry snapshot was not updated with the thinking chunk")
}

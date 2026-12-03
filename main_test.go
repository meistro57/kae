package main

import (
	"testing"

	"github.com/meistro57/kae/internal/agent"
)

// Regression: GraphSnap.Cycles is incremented at the start of a cycle, so a
// headless/dashboard loop that stops when cycles >= max kills the final cycle
// before ingestion can write. Only PhaseStable means the run is done.
func TestRunCompleteIgnoresMidCycleSnapshot(t *testing.T) {
	ev := agent.Event{Phase: agent.PhaseIngest}
	if runComplete(ev) {
		t.Fatal("an ingest event must not end the run")
	}

	ev.Phase = agent.PhaseEmbed
	if runComplete(ev) {
		t.Fatal("an embed event must not end the run")
	}

	ev.Phase = agent.PhaseStable
	if !runComplete(ev) {
		t.Fatal("PhaseStable must end the run")
	}
}

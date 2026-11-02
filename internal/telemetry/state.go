// Package telemetry writes a small, atomically replaced snapshot of a live
// engine run so out-of-process dashboards can read phase and streamed text.
package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// State is the on-disk snapshot consumed by the kae-dash dashboard.
type State struct {
	GeneratedAt time.Time `json:"generatedAt"`
	RunID       string    `json:"runId"`
	Phase       string    `json:"phase"`
	Focus       string    `json:"focus"`
	Cycle       int       `json:"cycle"`
	Nodes       int       `json:"nodes"`
	Edges       int       `json:"edges"`
	Anomalies   int       `json:"anomalies"`
	Sources     int       `json:"sources"`
	TopNodes    []string  `json:"topNodes"`
	TopWeights  []float64 `json:"topWeights"`
	MaxCycles   int       `json:"maxCycles"`
	Stable      bool      `json:"stable"`
	Thinking    string    `json:"thinking"`
	Output      string    `json:"output"`
	Report      string    `json:"report"`
}

// Write atomically writes state to path, creating parent directories.
func Write(path string, state State) error {
	if state.GeneratedAt.IsZero() {
		state.GeneratedAt = time.Now()
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Read loads a snapshot. It returns os.ErrNotExist when no snapshot exists.
func Read(path string) (State, error) {
	var state State
	raw, err := os.ReadFile(path)
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(raw, &state)
	return state, err
}

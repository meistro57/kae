package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/meistro57/kae/internal/config"
	"github.com/meistro57/kae/internal/discourse"
	"github.com/meistro57/kae/internal/graph"
)

func TestReportPhaseStreamsCycleToDiscourse(t *testing.T) {
	var mu sync.Mutex
	var bodies []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload struct {
			Raw string `json:"raw"`
		}
		_ = json.Unmarshal(raw, &payload)
		mu.Lock()
		bodies = append(bodies, payload.Raw)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":1,"topic_id":1}`))
	}))
	defer server.Close()

	eng := &Engine{
		cfg:       &config.Config{},
		graph:     graph.New(),
		events:    make(chan Event, 8),
		runID:     "run_test",
		focus:     "causal emergence",
		cycle:     1,
		discourse: discourse.NewStreamer(discourse.Config{BaseURL: server.URL, APIKey: "secret"}),
	}

	eng.reportPhase()
	eng.discourse.Close()

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("posted %d cycle reports, want 1", len(bodies))
	}
	if !strings.Contains(bodies[0], "## Cycle 1") {
		t.Fatalf("cycle report missing header: %q", bodies[0])
	}
	if !strings.Contains(bodies[0], "Emergent concepts") {
		t.Fatalf("cycle report missing concepts section: %q", bodies[0])
	}
}

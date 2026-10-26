package dashboard

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"

	"github.com/meistro57/kae/internal/agent"
)

// Broker fans the engine event stream out to every connected SSE client.
type Broker struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

func NewBroker() *Broker {
	return &Broker{clients: make(map[chan []byte]struct{})}
}

// Publish relays a single event to every connected SSE client.
func (b *Broker) Publish(ev agent.Event) {
	payload, err := json.Marshal(makeEventView(ev))
	if err != nil {
		return
	}
	b.mu.Lock()
	for c := range b.clients {
		select {
		case c <- payload:
		default: // drop for slow clients rather than block the engine
		}
	}
	b.mu.Unlock()
}

// Close ends the stream for every connected client.
func (b *Broker) Close() {
	b.mu.Lock()
	for c := range b.clients {
		close(c)
		delete(b.clients, c)
	}
	b.mu.Unlock()
}

// eventView shapes an agent.Event into the JSON the browser consumes.
type eventView struct {
	Phase       string   `json:"phase"`
	Focus       string   `json:"focus"`
	OutputChunk string   `json:"outputChunk"`
	ReportLine  string   `json:"reportLine"`
	Nodes       int      `json:"nodes"`
	Edges       int      `json:"edges"`
	Anomalies   int      `json:"anomalies"`
	Sources     int      `json:"sources"`
	Cycles      int      `json:"cycles"`
	TopNodes    []string `json:"topNodes"`
	QdrantOK    bool     `json:"qdrantOK"`
	Vectors     int      `json:"vectors"`
}

func makeEventView(ev agent.Event) eventView {
	v := eventView{
		Phase:       string(ev.Phase),
		Focus:       ev.Focus,
		OutputChunk: ev.OutputChunk,
		ReportLine:  ev.ReportLine,
	}
	s := ev.GraphSnap
	v.Nodes = s.Nodes
	v.Edges = s.Edges
	v.Anomalies = s.Anomalies
	v.Sources = s.Sources
	v.Cycles = s.Cycles
	v.TopNodes = s.TopNodes
	v.QdrantOK = s.QdrantOK
	v.Vectors = s.QdrantVectors
	return v
}

// Handler returns an http.Handler serving the dashboard UI and SSE endpoint.
func Handler(b *Broker) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, indexHTML)
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		ch := make(chan []byte, 128)
		b.mu.Lock()
		b.clients[ch] = struct{}{}
		b.mu.Unlock()
		defer func() {
			b.mu.Lock()
			delete(b.clients, ch)
			b.mu.Unlock()
		}()
		for payload := range ch {
			fmt.Fprintf(w, "data: %s\n\n", payload)
			flusher.Flush()
		}
	})
	return mux
}

// Serve starts the dashboard HTTP server on the given address.
func Serve(addr string, b *Broker) error {
	log.Printf("Kae live dashboard -> http://%s", addr)
	return http.ListenAndServe(addr, Handler(b))
}

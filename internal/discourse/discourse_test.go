package discourse

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type recordedPost struct {
	topicID  int
	title    string
	raw      string
	category int
	apiKey   string
	username string
}

func newTestServer(t *testing.T) (*httptest.Server, func() []recordedPost) {
	t.Helper()

	var mu sync.Mutex
	var posts []recordedPost
	nextPostID := 100
	nextTopicID := 7

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/posts.json" {
			t.Errorf("unexpected path %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method %q", r.Method)
		}

		body, _ := io.ReadAll(r.Body)
		var payload struct {
			Title    string `json:"title"`
			Raw      string `json:"raw"`
			TopicID  int    `json:"topic_id"`
			Category int    `json:"category"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Errorf("decode payload: %v", err)
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}

		mu.Lock()
		posts = append(posts, recordedPost{
			topicID:  payload.TopicID,
			title:    payload.Title,
			raw:      payload.Raw,
			category: payload.Category,
			apiKey:   r.Header.Get("Api-Key"),
			username: r.Header.Get("Api-Username"),
		})
		nextPostID++
		postID := nextPostID
		topicID := payload.TopicID
		created := false
		if topicID == 0 {
			topicID = nextTopicID
			nextTopicID++
			created = true
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       postID,
			"topic_id": topicID,
			"created":  created,
		})
	}))
	t.Cleanup(server.Close)

	return server, func() []recordedPost {
		mu.Lock()
		defer mu.Unlock()
		out := make([]recordedPost, len(posts))
		copy(out, posts)
		return out
	}
}

func TestClientCreateTopicAndReply(t *testing.T) {
	server, recorded := newTestServer(t)
	client := New(Config{
		BaseURL:  server.URL + "/",
		APIKey:   "secret",
		Username: "kae-bot",
		Category: 12,
	})

	topic, err := client.CreateTopic(context.Background(), "My Topic", "first body")
	if err != nil {
		t.Fatalf("create topic: %v", err)
	}
	if topic.TopicID != 7 {
		t.Fatalf("topic id = %d, want 7", topic.TopicID)
	}

	reply, err := client.CreateReply(context.Background(), topic.TopicID, "second body")
	if err != nil {
		t.Fatalf("create reply: %v", err)
	}
	if reply.TopicID != topic.TopicID {
		t.Fatalf("reply topic id = %d, want %d", reply.TopicID, topic.TopicID)
	}

	posts := recorded()
	if len(posts) != 2 {
		t.Fatalf("recorded %d posts, want 2", len(posts))
	}
	if posts[0].title != "My Topic" || posts[0].raw != "first body" {
		t.Fatalf("unexpected topic payload: %+v", posts[0])
	}
	if posts[0].category != 12 {
		t.Fatalf("category = %d, want 12", posts[0].category)
	}
	if posts[1].topicID != 7 || posts[1].raw != "second body" {
		t.Fatalf("unexpected reply payload: %+v", posts[1])
	}
	for _, p := range posts {
		if p.apiKey != "secret" || p.username != "kae-bot" {
			t.Fatalf("missing auth headers: %+v", p)
		}
	}
}

func TestStreamerStacksCyclesInOneThread(t *testing.T) {
	server, recorded := newTestServer(t)
	streamer := NewStreamer(Config{BaseURL: server.URL, APIKey: "secret"})

	streamer.PostCycle("KAE Run - test", "## Cycle 1\nbody one")
	streamer.PostCycle("KAE Run - test", "## Cycle 2\nbody two")
	streamer.PostCycle("KAE Run - test", "## Cycle 3\nbody three")
	streamer.Close()

	if err := streamer.LastError(); err != nil {
		t.Fatalf("streamer error: %v", err)
	}

	posts := recorded()
	if len(posts) != 3 {
		t.Fatalf("recorded %d posts, want 3", len(posts))
	}
	if posts[0].title != "KAE Run - test" {
		t.Fatalf("first post should create the topic, got title %q", posts[0].title)
	}
	if posts[0].topicID != 0 {
		t.Fatalf("first post should not target an existing topic, got %d", posts[0].topicID)
	}
	for i, p := range posts[1:] {
		if p.topicID != 7 {
			t.Fatalf("post %d topic id = %d, want 7", i+2, p.topicID)
		}
	}
	if streamer.TopicID() != 7 {
		t.Fatalf("streamer topic id = %d, want 7", streamer.TopicID())
	}
}

func TestStreamerUsesConfiguredTopic(t *testing.T) {
	server, recorded := newTestServer(t)
	streamer := NewStreamer(Config{BaseURL: server.URL, APIKey: "secret", TopicID: 42})

	streamer.PostCycle("ignored", "first body")
	streamer.PostCycle("ignored", "second body")
	streamer.Close()

	posts := recorded()
	if len(posts) != 2 {
		t.Fatalf("recorded %d posts, want 2", len(posts))
	}
	for _, p := range posts {
		if p.title != "" {
			t.Fatalf("configured topic should never create a new topic, got title %q", p.title)
		}
		if p.topicID != 42 {
			t.Fatalf("topic id = %d, want 42", p.topicID)
		}
	}
}

func TestClientRetriesRateLimit(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			http.Error(w, `{"errors":["rate limited"]}`, http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":1,"topic_id":2}`))
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, APIKey: "secret"})
	result, err := client.CreateReply(context.Background(), 2, "body")
	if err != nil {
		t.Fatalf("create reply: %v", err)
	}
	if result.TopicID != 2 {
		t.Fatalf("topic id = %d, want 2", result.TopicID)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestPostCycleAfterCloseIsIgnored(t *testing.T) {
	server, recorded := newTestServer(t)
	streamer := NewStreamer(Config{BaseURL: server.URL, APIKey: "secret"})
	streamer.PostCycle("KAE Run", "first body")
	streamer.Close()
	streamer.PostCycle("KAE Run", "late body")
	streamer.Close()

	posts := recorded()
	if len(posts) != 1 {
		t.Fatalf("recorded %d posts, want 1", len(posts))
	}
	if posts[0].raw != "first body" {
		t.Fatalf("unexpected body %q", posts[0].raw)
	}
}

func TestClientRequiresConfiguration(t *testing.T) {
	client := New(Config{})
	if _, err := client.CreateTopic(context.Background(), "title", "body"); err == nil {
		t.Fatal("expected an error when the client is not configured")
	}
}

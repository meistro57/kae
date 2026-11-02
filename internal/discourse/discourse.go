// Package discourse streams KAE cycle reports to a Discourse forum.
//
// A run maps to one Discourse thread: the first cycle creates the topic and
// every following cycle is appended to it as a reply, so the thread grows as
// the run progresses. Posting is asynchronous and best-effort — a forum that
// is slow or down must never stall or fail the archaeology run.
package discourse

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Config describes how to reach a Discourse instance.
type Config struct {
	BaseURL  string
	APIKey   string
	Username string
	Category int // optional category id for a newly created topic
	TopicID  int // optional existing topic to append to (no topic is created)
	Timeout  time.Duration
}

// Enabled reports whether enough configuration is present to post.
func (c Config) Enabled() bool {
	return strings.TrimSpace(c.BaseURL) != "" && strings.TrimSpace(c.APIKey) != ""
}

// PostResult is the subset of the Discourse post response we care about.
type PostResult struct {
	ID      int `json:"id"`
	TopicID int `json:"topic_id"`
}

// Client is a minimal Discourse posts API client.
type Client struct {
	cfg  Config
	http *http.Client
}

// New builds a Client. BaseURL may include a subdirectory (e.g. a forum mounted
// at /forum) and trailing slashes are ignored.
func New(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: timeout},
	}
}

// CreateTopic creates a new forum topic and returns its ids.
func (c *Client) CreateTopic(ctx context.Context, title, raw string) (PostResult, error) {
	payload := map[string]any{
		"title": strings.TrimSpace(title),
		"raw":   raw,
	}
	if c.cfg.Category > 0 {
		payload["category"] = c.cfg.Category
	}
	return c.post(ctx, payload)
}

// CreateReply appends a post to an existing topic.
func (c *Client) CreateReply(ctx context.Context, topicID int, raw string) (PostResult, error) {
	return c.post(ctx, map[string]any{
		"topic_id": topicID,
		"raw":      raw,
	})
}

func (c *Client) post(ctx context.Context, payload map[string]any) (PostResult, error) {
	var result PostResult
	if !c.cfg.Enabled() {
		return result, fmt.Errorf("discourse: missing base URL or API key")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return result, err
	}

	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + "/posts.json"
	username := strings.TrimSpace(c.cfg.Username)
	if username == "" {
		username = "system"
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			wait := time.Duration(attempt) * 500 * time.Millisecond
			select {
			case <-ctx.Done():
				return result, ctx.Err()
			case <-time.After(wait):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return result, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Api-Key", c.cfg.APIKey)
		req.Header.Set("Api-Username", username)
		req.Header.Set("Accept", "application/json")

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
			continue
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if err := json.Unmarshal(data, &result); err != nil {
				return result, fmt.Errorf("discourse: decode response: %w", err)
			}
			return result, nil
		}

		lastErr = fmt.Errorf("discourse: %s returned %s: %s",
			endpoint, resp.Status, strings.TrimSpace(string(data)))

		// Only rate limits and server errors are worth retrying.
		if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
			return result, lastErr
		}
	}
	return result, lastErr
}

// Streamer serialises cycle posts into a single forum thread.
type Streamer struct {
	client  *Client
	topicID int
	title   string

	ch   chan cyclePost
	done chan struct{}
	once sync.Once

	sendMu sync.RWMutex
	closed bool

	mu      sync.Mutex
	lastErr error
}

type cyclePost struct {
	title string
	body  string
}

// NewStreamer starts a background poster. When cfg.TopicID is set every cycle
// is appended to that existing thread; otherwise the first cycle creates one.
func NewStreamer(cfg Config) *Streamer {
	client := New(cfg)
	s := &Streamer{
		client:  client,
		topicID: cfg.TopicID,
		ch:      make(chan cyclePost, 128),
		done:    make(chan struct{}),
	}
	go s.loop()
	return s
}

// PostCycle queues one cycle's report for the run thread. It never blocks: if
// posting falls behind, later cycles are dropped rather than the engine.
func (s *Streamer) PostCycle(title, body string) {
	if strings.TrimSpace(body) == "" {
		return
	}
	s.sendMu.RLock()
	defer s.sendMu.RUnlock()
	if s.closed {
		return
	}
	select {
	case s.ch <- cyclePost{title: title, body: body}:
	default:
	}
}

// Close flushes queued posts and stops the background worker. It is safe to
// call more than once.
func (s *Streamer) Close() {
	s.once.Do(func() {
		s.sendMu.Lock()
		s.closed = true
		close(s.ch)
		s.sendMu.Unlock()
		<-s.done
	})
}

// LastError returns the most recent posting failure, if any.
func (s *Streamer) LastError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr
}

func (s *Streamer) loop() {
	defer close(s.done)
	for c := range s.ch {
		if err := s.post(c); err != nil {
			s.mu.Lock()
			s.lastErr = err
			s.mu.Unlock()
		}
	}
}

func (s *Streamer) post(c cyclePost) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	s.mu.Lock()
	topicID := s.topicID
	s.mu.Unlock()

	if topicID == 0 {
		title := strings.TrimSpace(c.title)
		if title == "" {
			title = "KAE Run"
		}
		result, err := s.client.CreateTopic(ctx, title, c.body)
		if err != nil {
			return err
		}
		topicID = result.TopicID
		if topicID == 0 {
			topicID = result.ID
		}
		s.mu.Lock()
		s.topicID = topicID
		s.mu.Unlock()
		return nil
	}

	_, err := s.client.CreateReply(ctx, topicID, c.body)
	return err
}

// TopicID returns the thread currently being posted to, or 0 before the first
// successful post.
func (s *Streamer) TopicID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.topicID
}

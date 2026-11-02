package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWithAuthRequiresToken(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	srv := &Server{cfg: Config{Token: "s3cret"}}
	protected := srv.withAuth(handler)

	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", rec.Code)
	}

	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?token=s3cret", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("query token status = %d, want 200", rec.Code)
	}
	if cookie := rec.Result().Cookies(); len(cookie) == 0 || cookie[0].Name != "kae_dash_token" {
		t.Fatalf("expected auth cookie, got %v", cookie)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "kae_dash_token", Value: "s3cret"})
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cookie token status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?token=wrong", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", rec.Code)
	}
}

func TestWithAuthAllowsHealthWithoutToken(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	srv := &Server{cfg: Config{Token: "s3cret"}}
	rec := httptest.NewRecorder()
	srv.withAuth(handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}
}

func TestWithAuthDisabledWithoutToken(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	srv := &Server{cfg: Config{}}
	rec := httptest.NewRecorder()
	srv.withAuth(handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestWithHeaders(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	srv := &Server{cfg: Config{}}
	rec := httptest.NewRecorder()
	srv.withHeaders(handler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff header")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing no-store header")
	}
}

func TestStreamSurvivesReconnect(t *testing.T) {
	collector := NewCollector(Config{})
	srv := NewServer(collector, Config{})

	for attempt := 0; attempt < 2; attempt++ {
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/api/stream", nil).WithContext(ctx)
		rec := httptest.NewRecorder()

		done := make(chan struct{})
		go func() {
			srv.handleStream(rec, req)
			close(done)
		}()

		waitForSubscribers(t, collector, 1)
		collector.publish(State{Version: "test", IntervalSec: 2})
		time.Sleep(50 * time.Millisecond)
		cancel()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("stream handler did not exit after disconnect")
		}

		body := rec.Body.String()
		if !strings.Contains(body, "event: state") {
			t.Fatalf("attempt %d: stream body missing state event: %q", attempt, body)
		}
		waitForSubscribers(t, collector, 0)
	}
}

func waitForSubscribers(t *testing.T, c *Collector, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.subMu.Lock()
		n := len(c.subs)
		c.subMu.Unlock()
		if n == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	c.subMu.Lock()
	n := len(c.subs)
	c.subMu.Unlock()
	t.Fatalf("subscribers = %d, want %d", n, want)
}

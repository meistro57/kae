package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const dashboardVersion = "1.0.0"

type Config struct {
	Addr      string
	QdrantURL string
	KaeDir    string
	StateDir  string
	LiveState string
	Token     string
	Interval  time.Duration
	Once      bool
}

func main() {
	cfg := parseFlags()

	if err := os.MkdirAll(cfg.StateDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "could not create state dir:", err)
		os.Exit(1)
	}

	logPath := filepath.Join(cfg.StateDir, "dashboard.log")
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		log.SetOutput(f)
		log.SetFlags(log.LstdFlags | log.Lmsgprefix)
		log.SetPrefix("[kae-dash] ")
		defer f.Close()
	}

	collector := NewCollector(cfg)

	if cfg.Once {
		state := collector.Collect(context.Background())
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(state); err != nil {
			fmt.Fprintln(os.Stderr, "encode state:", err)
			os.Exit(1)
		}
		return
	}

	if !isLoopbackAddr(cfg.Addr) && cfg.Token == "" {
		fmt.Fprintln(os.Stderr,
			"refusing to bind beyond loopback without an access token; pass --token or set KAE_DASH_TOKEN")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go collector.Run(ctx)

	srv := NewServer(collector, cfg)

	// Fail before announcing. Anything printed before a failed bind is a
	// success claim about a server that never started.
	if err := srv.CheckBind(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	url := displayURL(cfg)
	fmt.Printf("KAE live dashboard: %s\n", url)
	if cfg.Token == "" {
		fmt.Println("access token: none (loopback only)")
	}
	fmt.Printf("watching: %s  qdrant: %s  refresh: %s\n", cfg.KaeDir, cfg.QdrantURL, cfg.Interval)
	log.Printf("listening on %s (token=%v)", cfg.Addr, cfg.Token != "")

	if err := srv.ListenAndServe(ctx); err != nil {
		log.Fatal(err)
	}
}

func parseFlags() Config {
	home, _ := os.UserHomeDir()
	defaultKaeDir := "/home/mark/kae"
	if _, err := os.Stat(filepath.Join(defaultKaeDir, "go.mod")); err != nil {
		if wd, err := os.Getwd(); err == nil {
			defaultKaeDir = wd
		} else {
			defaultKaeDir = home
		}
	}

	addr := flag.String("addr", "127.0.0.1:8099", "HTTP listen address (use 0.0.0.0:8099 for LAN access)")
	qdrant := flag.String("qdrant", envOr("QDRANT_URL", "http://localhost:6333"), "Qdrant REST URL")
	kaeDir := flag.String("kae-dir", defaultKaeDir, "directory containing KAE reports and the kae binary")
	stateDir := flag.String("state-dir", "", "directory for dashboard logs/state (default <kae-dir>/.kae-dash)")
	liveState := flag.String("live-state", "", "live engine telemetry file (default <kae-dir>/.kae-dash/live.json)")
	token := flag.String("token", envOr("KAE_DASH_TOKEN", ""),
		"access token required for all dashboard routes (env: KAE_DASH_TOKEN). Required when binding beyond loopback")
	interval := flag.Duration("interval", 2*time.Second, "collection interval")
	once := flag.Bool("once", false, "collect one snapshot, print JSON, and exit")
	flag.Parse()

	if *stateDir == "" {
		*stateDir = filepath.Join(*kaeDir, ".kae-dash")
	}
	if *liveState == "" {
		*liveState = filepath.Join(*stateDir, "live.json")
	}

	return Config{
		Addr:      *addr,
		QdrantURL: strings.TrimRight(*qdrant, "/"),
		KaeDir:    *kaeDir,
		StateDir:  *stateDir,
		LiveState: *liveState,
		Token:     *token,
		Interval:  *interval,
		Once:      *once,
	}
}

func displayURL(cfg Config) string {
	host := cfg.Addr
	if strings.HasPrefix(host, "0.0.0.0:") {
		host = "127.0.0.1:" + strings.TrimPrefix(host, "0.0.0.0:")
	}
	url := "http://" + host + "/"
	if cfg.Token != "" {
		url += "?token=" + cfg.Token
	}
	return url
}

// isLoopbackAddr reports whether addr binds only to the loopback interface.
// An empty host (":8099") binds every interface and is not loopback.
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

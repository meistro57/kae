package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	// Core
	OpenRouterKey string
	Model         string // primary thinking model
	FastModel     string // cheap bulk model
	QdrantURL     string
	MaxCycles     int
	Seed          string
	SharedMemory  bool
	// ArxivCategories overrides the built-in arXiv category list used for
	// ingestion. The default list is physics/biology/AI oriented; a question
	// in mathematics or another field will be starved of its own literature
	// unless the categories are set explicitly. Empty = use the default.
	ArxivCategories []string
	// ArxivMaxPerCat is how many papers are fetched per category per ingest
	// phase. Zero means use the built-in default (1).
	ArxivMaxPerCat  int
	ResumeGraphPath string
	SaveGraphPath   string
	LiveStatePath   string
	// CheckpointDir records per-run embed/upsert progress so an interrupted
	// ingestion can resume without redoing verified batches. Empty disables
	// checkpointing.
	CheckpointDir string

	// Embeddings — optional OpenAI-compatible endpoint
	EmbeddingsURL   string
	EmbeddingsKey   string
	EmbeddingsModel string
	// EmbeddingsDim is the expected vector size. Zero means the built-in
	// default. It must match the target collection or writes are refused.
	EmbeddingsDim int

	// Additional provider keys
	AnthropicKey string
	OpenAIKey    string
	GeminiKey    string
	OllamaURL    string

	// Ensemble mode (Tier 1.1)
	EnsembleMode   bool
	EnsembleModels []string // "provider:model" strings

	// Run controller (Tier 1.2)
	NoveltyThreshold float64 // new_nodes/total below this → stagnant
	StagnationWindow int     // consecutive stagnant cycles before stop
	BranchThreshold  float64 // anomaly score above this → branch
	MaxBranches      int     // 0 = unlimited

	// Meta-analysis (Tier 1.3)
	RunAnalysis     bool
	MinAnalysisRuns int

	// Citation crawl (Tier 2 — wired into score phase)
	CiteCrawlEnabled         bool    // trigger citation crawl on anomaly detection
	CitationAnomalyThreshold float64 // min anomaly score to trigger crawl (0–1)

	// Discourse streaming (Tier 2) — one cycle report = one forum post
	DiscourseURL      string
	DiscourseAPIKey   string
	DiscourseUsername string
	DiscourseCategory int
	DiscourseTopicID  int
}

// DiscourseEnabled reports whether cycle reports should be streamed to a forum.
func (c Config) DiscourseEnabled() bool {
	return strings.TrimSpace(c.DiscourseURL) != "" && strings.TrimSpace(c.DiscourseAPIKey) != ""
}

func Load() (*Config, error) {
	_ = godotenv.Load() // load .env if present; ignore error if missing

	key := os.Getenv("OPENROUTER_API_KEY")
	// OpenRouter key is required unless the user plans to use other providers
	// exclusively — we still load it but will only fail at stream time.
	return &Config{
		OpenRouterKey:   key,
		AnthropicKey:    os.Getenv("ANTHROPIC_API_KEY"),
		OpenAIKey:       os.Getenv("OPENAI_API_KEY"),
		GeminiKey:       os.Getenv("GEMINI_API_KEY"),
		OllamaURL:       os.Getenv("OLLAMA_URL"),
		Model:           "deepseek/deepseek-v4-pro",
		FastModel:       "google/gemini-2.5-flash",
		QdrantURL:       envOr("QDRANT_URL", "http://localhost:6333"),
		CheckpointDir:   envOr("KAE_CHECKPOINT_DIR", ".kae-checkpoints"),
		EmbeddingsURL:   os.Getenv("EMBEDDINGS_URL"),
		EmbeddingsKey:   envOr("EMBEDDINGS_KEY", key),
		EmbeddingsModel: os.Getenv("EMBEDDINGS_MODEL"),
		EmbeddingsDim:   envInt("EMBEDDINGS_DIM"),
		LiveStatePath:   os.Getenv("KAE_LIVE_STATE"),
		// Discourse cycle streaming — enabled when URL and key are both set
		DiscourseURL:      os.Getenv("DISCOURSE_URL"),
		DiscourseAPIKey:   os.Getenv("DISCOURSE_API_KEY"),
		DiscourseUsername: envOr("DISCOURSE_API_USERNAME", "system"),
		DiscourseCategory: envInt("DISCOURSE_CATEGORY"),
		DiscourseTopicID:  envInt("DISCOURSE_TOPIC_ID"),
		// Run controller defaults
		NoveltyThreshold: 0.05,
		StagnationWindow: 3,
		BranchThreshold:  0.7,
		MaxBranches:      4,
		// Meta-analysis defaults
		MinAnalysisRuns: 2,
		// Citation crawl defaults — on by default, fires at 0.5 anomaly score
		CiteCrawlEnabled:         true,
		CitationAnomalyThreshold: 0.5,
	}, nil
}

// ProviderKeys returns the subset of Config needed by llm.NewProvider.
// Importing this avoids a circular dependency between config and llm.
func (c *Config) ProviderKeys() interface{} {
	// Returned as any to avoid importing llm here; callers cast to llm.ProviderKeys.
	return struct {
		OpenRouterKey string
		AnthropicKey  string
		OpenAIKey     string
		GeminiKey     string
		OllamaURL     string
	}{
		OpenRouterKey: c.OpenRouterKey,
		AnthropicKey:  c.AnthropicKey,
		OpenAIKey:     c.OpenAIKey,
		GeminiKey:     c.GeminiKey,
		OllamaURL:     c.OllamaURL,
	}
}

// Validate checks that at least one provider key is set.
func (c *Config) Validate() error {
	if c.OpenRouterKey == "" &&
		c.AnthropicKey == "" &&
		c.OpenAIKey == "" &&
		c.GeminiKey == "" &&
		!strings.Contains(c.Model, "ollama:") {
		return fmt.Errorf("no API key set — provide at least one of: " +
			"OPENROUTER_API_KEY, ANTHROPIC_API_KEY, OPENAI_API_KEY, GEMINI_API_KEY")
	}
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string) int {
	v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	if err != nil {
		return 0
	}
	return v
}

package config

import "testing"

func TestLoadDiscourseSettingsFromEnv(t *testing.T) {
	t.Setenv("DISCOURSE_URL", "https://forum.example.com")
	t.Setenv("DISCOURSE_API_KEY", "secret")
	t.Setenv("DISCOURSE_API_USERNAME", "kae-bot")
	t.Setenv("DISCOURSE_CATEGORY", "12")
	t.Setenv("DISCOURSE_TOPIC_ID", "345")
	t.Setenv("KAE_LIVE_STATE", "/tmp/kae-live.json")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.DiscourseEnabled() {
		t.Fatal("discourse should be enabled when URL and key are set")
	}
	if cfg.DiscourseURL != "https://forum.example.com" {
		t.Fatalf("url = %q", cfg.DiscourseURL)
	}
	if cfg.DiscourseAPIKey != "secret" {
		t.Fatalf("key = %q", cfg.DiscourseAPIKey)
	}
	if cfg.DiscourseUsername != "kae-bot" {
		t.Fatalf("username = %q", cfg.DiscourseUsername)
	}
	if cfg.DiscourseCategory != 12 || cfg.DiscourseTopicID != 345 {
		t.Fatalf("ids = (%d, %d)", cfg.DiscourseCategory, cfg.DiscourseTopicID)
	}
	if cfg.LiveStatePath != "/tmp/kae-live.json" {
		t.Fatalf("live state path = %q", cfg.LiveStatePath)
	}
}

func TestDiscourseDefaultsAndDisabled(t *testing.T) {
	t.Setenv("DISCOURSE_URL", "")
	t.Setenv("DISCOURSE_API_KEY", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.DiscourseEnabled() {
		t.Fatal("discourse should be disabled without URL and key")
	}
	if cfg.DiscourseUsername != "system" {
		t.Fatalf("username = %q, want system", cfg.DiscourseUsername)
	}
	if cfg.DiscourseCategory != 0 || cfg.DiscourseTopicID != 0 {
		t.Fatalf("ids = (%d, %d), want 0", cfg.DiscourseCategory, cfg.DiscourseTopicID)
	}
}

func TestDiscourseEnabledRequiresBothValues(t *testing.T) {
	if (Config{DiscourseURL: "https://forum.example.com"}).DiscourseEnabled() {
		t.Fatal("URL alone should not enable discourse")
	}
	if (Config{DiscourseAPIKey: "secret"}).DiscourseEnabled() {
		t.Fatal("key alone should not enable discourse")
	}
	if !(Config{DiscourseURL: "https://forum.example.com", DiscourseAPIKey: "secret"}).DiscourseEnabled() {
		t.Fatal("URL and key should enable discourse")
	}
}

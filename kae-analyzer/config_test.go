package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Regression tests for analyzer configuration loading. retrieval-check used to
// return HTTP 401 unless the root .env had been sourced by hand and exported.

// envGuard restores every variable a test may have set.
func envGuard(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		for _, key := range []string{"KA_TEST_KEY", "KA_TEST_MODEL", "KA_TEST_DIM", "UNRELATED_KEY"} {
			_ = os.Unsetenv(key)
		}
	})
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func writeEnvFile(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadEnvironmentFromAnalyzerDirectory(t *testing.T) {
	envGuard(t)
	root := t.TempDir()
	analyzer := filepath.Join(root, "kae-analyzer")
	writeEnvFile(t, root, "KA_TEST_KEY=root-secret\nKA_TEST_MODEL=google/gemini-embedding-2\n")
	writeEnvFile(t, analyzer, "KA_TEST_DIM=3072\n")

	chdir(t, analyzer)
	path, applied := loadEnvironment()

	if path != filepath.Join(analyzer, ".env") {
		t.Fatalf("loaded %q, want the analyzer-local .env", path)
	}
	// The nearest .env wins; the root file is not merged in.
	if applied != 1 {
		t.Fatalf("applied %d variables, want 1", applied)
	}
	if got := os.Getenv("KA_TEST_DIM"); got != "3072" {
		t.Fatalf("KA_TEST_DIM = %q", got)
	}
	if got := os.Getenv("KA_TEST_KEY"); got != "" {
		t.Fatalf("KA_TEST_KEY leaked from a parent .env: %q", got)
	}
}

func TestLoadEnvironmentWalksUpToRepositoryRoot(t *testing.T) {
	envGuard(t)
	root := t.TempDir()
	analyzer := filepath.Join(root, "kae-analyzer")
	if err := os.MkdirAll(analyzer, 0o755); err != nil {
		t.Fatal(err)
	}
	writeEnvFile(t, root, "KA_TEST_KEY=root-secret\nKA_TEST_MODEL=google/gemini-embedding-2\n")

	chdir(t, analyzer)
	path, applied := loadEnvironment()

	if path != filepath.Join(root, ".env") {
		t.Fatalf("loaded %q, want the repository-root .env", path)
	}
	if applied != 2 {
		t.Fatalf("applied %d variables, want 2", applied)
	}
	if got := os.Getenv("KA_TEST_KEY"); got != "root-secret" {
		t.Fatalf("KA_TEST_KEY = %q", got)
	}
	if got := os.Getenv("KA_TEST_MODEL"); got != "google/gemini-embedding-2" {
		t.Fatalf("KA_TEST_MODEL = %q", got)
	}
}

func TestLoadEnvironmentFromRepositoryRoot(t *testing.T) {
	envGuard(t)
	root := t.TempDir()
	writeEnvFile(t, root, "KA_TEST_KEY=root-secret\n")

	chdir(t, root)
	path, applied := loadEnvironment()
	if path != filepath.Join(root, ".env") || applied != 1 {
		t.Fatalf("path=%q applied=%d", path, applied)
	}
	if got := os.Getenv("KA_TEST_KEY"); got != "root-secret" {
		t.Fatalf("KA_TEST_KEY = %q", got)
	}
}

// Explicit environment configuration must win over the file.
func TestLoadEnvironmentDoesNotOverrideExplicitVariables(t *testing.T) {
	envGuard(t)
	root := t.TempDir()
	writeEnvFile(t, root, "KA_TEST_KEY=from-file\nKA_TEST_MODEL=from-file-model\n")

	t.Setenv("KA_TEST_KEY", "from-environment")
	t.Setenv("KA_TEST_MODEL", "") // explicitly empty still counts as set

	chdir(t, root)
	_, applied := loadEnvironment()

	if applied != 0 {
		t.Fatalf("applied %d variables, want 0", applied)
	}
	if got := os.Getenv("KA_TEST_KEY"); got != "from-environment" {
		t.Fatalf("explicit key was overridden: %q", got)
	}
	if got := os.Getenv("KA_TEST_MODEL"); got != "" {
		t.Fatalf("explicit empty value was overridden: %q", got)
	}
}

func TestLoadEnvironmentHandlesFormatting(t *testing.T) {
	envGuard(t)
	root := t.TempDir()
	writeEnvFile(t, root, `
# comment
export KA_TEST_KEY="quoted-secret"
KA_TEST_MODEL='single-quoted'
KA_TEST_DIM=3072 # inline comment
not a valid line
`)
	chdir(t, root)
	_, applied := loadEnvironment()

	if applied != 3 {
		t.Fatalf("applied %d variables, want 3", applied)
	}
	if got := os.Getenv("KA_TEST_KEY"); got != "quoted-secret" {
		t.Fatalf("KA_TEST_KEY = %q", got)
	}
	if got := os.Getenv("KA_TEST_MODEL"); got != "single-quoted" {
		t.Fatalf("KA_TEST_MODEL = %q", got)
	}
	if got := os.Getenv("KA_TEST_DIM"); got != "3072" {
		t.Fatalf("KA_TEST_DIM = %q", got)
	}
}

func TestLoadEnvironmentWithoutDotEnvIsQuiet(t *testing.T) {
	envGuard(t)
	root := t.TempDir()
	chdir(t, root)

	path, applied := loadEnvironment()
	if path != "" || applied != 0 {
		t.Fatalf("path=%q applied=%d, want empty", path, applied)
	}
}

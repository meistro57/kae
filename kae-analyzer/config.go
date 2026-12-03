package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Environment loading for the analyzer.
//
// KAE's engine loads a .env file so secrets can live in the repository root.
// The analyzer used to rely on the caller having already exported those
// variables, so retrieval-check failed with HTTP 401 unless the shell had been
// primed by hand. This mirrors the engine's behaviour: find the nearest .env by
// walking up from the working directory, and never override a variable that is
// already set explicitly.
//
// Loaded values are never logged, returned or echoed: only the file path and
// the number of variables applied leave this package.

// loadEnvironment loads the nearest .env (if any) without overriding explicit
// environment variables. It returns the path it read and the number of
// variables it applied, for a non-secret diagnostic line.
func loadEnvironment() (path string, applied int) {
	return loadDotEnvWalk(os.Getwd)
}

type getwdFunc func() (string, error)

func loadDotEnvWalk(getwd getwdFunc) (string, int) {
	dir, err := getwd()
	if err != nil {
		return "", 0
	}
	path, ok := findDotEnv(dir)
	if !ok {
		return "", 0
	}
	applied, err := applyDotEnv(path)
	if err != nil {
		return "", 0
	}
	return path, applied
}

// findDotEnv walks up from dir looking for a .env file. It returns the first
// match, or "" when the filesystem root is reached.
func findDotEnv(dir string) (string, bool) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	for {
		candidate := filepath.Join(dir, ".env")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// applyDotEnv sets variables from path, skipping any key that already exists in
// the environment. An explicitly empty variable still counts as set, matching
// the engine's loader.
func applyDotEnv(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	applied := 0
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		key, value, ok := parseEnvLine(scanner.Text())
		if !ok {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			continue
		}
		applied++
	}
	if err := scanner.Err(); err != nil {
		return applied, err
	}
	return applied, nil
}

func parseEnvLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimPrefix(line, "export ")
	k, v, found := strings.Cut(line, "=")
	if !found {
		return "", "", false
	}
	k = strings.TrimSpace(k)
	if k == "" || strings.ContainsAny(k, " \t") {
		return "", "", false
	}
	v = strings.TrimSpace(v)
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
		v = v[1 : len(v)-1]
	} else if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return k, v, true
}

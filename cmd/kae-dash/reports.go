package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ReportSummary struct {
	File      string    `json:"file"`
	Seed      string    `json:"seed"`
	Size      int64     `json:"size"`
	Modified  time.Time `json:"modified"`
	Cycles    int       `json:"cycles"`
	Nodes     int       `json:"nodes"`
	Edges     int       `json:"edges"`
	Anomalies int       `json:"anomalies"`
	Title     string    `json:"title,omitempty"`
}

type reportCacheEntry struct {
	size     int64
	modified time.Time
	summary  ReportSummary
}

var (
	reportNameRe = regexp.MustCompile(`^report_(.+)_(\d{8})_(\d{6})\.md$`)
	cycleLineRe  = regexp.MustCompile(`(?m)^## Cycle (\d+)[^\n]*\n\*\*Graph:\*\* Nodes: (\d+) \| Edges: (\d+) \| Anomalies: (\d+)`)
)

func scanReports(dir string, cache map[string]reportCacheEntry) []ReportSummary {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var reports []ReportSummary
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		file := entry.Name()
		m := reportNameRe.FindStringSubmatch(file)
		if m == nil {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		cached, ok := cache[file]
		if ok && cached.size == info.Size() && cached.modified.Equal(info.ModTime()) {
			reports = append(reports, cached.summary)
			continue
		}
		summary := parseReportSummary(filepath.Join(dir, file), m[1])
		summary.File = file
		summary.Seed = strings.ReplaceAll(m[1], "_", " ")
		summary.Size = info.Size()
		summary.Modified = info.ModTime()
		cache[file] = reportCacheEntry{size: info.Size(), modified: info.ModTime(), summary: summary}
		reports = append(reports, summary)
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Modified.After(reports[j].Modified) })
	if len(reports) > 24 {
		reports = reports[:24]
	}
	return reports
}

func parseReportSummary(path, seed string) ReportSummary {
	summary := ReportSummary{}
	f, err := os.Open(path)
	if err != nil {
		return summary
	}
	defer f.Close()
	buf := make([]byte, 512<<10)
	n, _ := f.Read(buf)
	text := string(buf[:n])
	matches := cycleLineRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return summary
	}
	last := matches[len(matches)-1]
	summary.Cycles = len(matches)
	summary.Nodes, _ = strconv.Atoi(last[2])
	summary.Edges, _ = strconv.Atoi(last[3])
	summary.Anomalies, _ = strconv.Atoi(last[4])
	summary.Seed = strings.ReplaceAll(seed, "_", " ")
	return summary
}

func readReport(dir, file string) (string, error) {
	if filepath.Base(file) != file || !strings.HasPrefix(file, "report_") || !strings.HasSuffix(file, ".md") {
		return "", os.ErrInvalid
	}
	path := filepath.Join(dir, file)
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > 4<<20 {
		return "", os.ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

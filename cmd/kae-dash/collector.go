package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/meistro57/kae/internal/telemetry"
)

type Collector struct {
	cfg Config
	qc  *Qdrant

	mu        sync.RWMutex
	state     State
	stateJSON []byte

	subMu sync.Mutex
	subs  map[chan []byte]struct{}

	prevProc map[int]procSample
	prevIO   map[int]ioSample

	runMeta     map[string]*runMeta
	activeRunID string
	seenNodes   map[string]bool
	seenChunks  map[string]bool
	recentNodes []string
	samples     []Sample
	activity    []Activity
	booted      bool

	knownReports map[string]int64
	reportCache  map[string]reportCacheEntry
}

type runMeta struct {
	sig        string
	lastChange time.Time
	firstSeen  time.Time
}

type runAgg struct {
	ID              string
	Started         time.Time
	Nodes           []NodeView
	Chunks          []ChunkMeta
	TopicCount      map[string]int
	DomainCount     map[string]int
	SourceCount     map[string]int
	DistinctSources map[string]bool
	Cycle           int
	Edges           int
	AnomalyCount    int
	WeightSum       float64
}

type NodeView struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Domain  string   `json:"domain"`
	Weight  float64  `json:"weight"`
	Anomaly bool     `json:"anomaly"`
	Cycle   int      `json:"cycle"`
	Sources []string `json:"sources,omitempty"`
}

type ChunkMeta struct {
	ID         string
	Source     string
	Topic      string
	Domain     string
	Confidence float64
}

type Bucket struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type RunView struct {
	ID                 string     `json:"id"`
	Seed               string     `json:"seed"`
	SeedSource         string     `json:"seedSource"`
	Topics             []Bucket   `json:"topics"`
	StartedAt          time.Time  `json:"startedAt"`
	ElapsedSec         float64    `json:"elapsedSec"`
	Active             bool       `json:"active"`
	Status             string     `json:"status"`
	Cycle              int        `json:"cycle"`
	MaxCycles          int        `json:"maxCycles"`
	CyclesPct          float64    `json:"cyclesPct"`
	Nodes              int        `json:"nodes"`
	Edges              int        `json:"edges"`
	Anomalies          int        `json:"anomalies"`
	Chunks             int        `json:"chunks"`
	Sources            int        `json:"sources"`
	TopNodes           []NodeView `json:"topNodes"`
	RecentNodes        []NodeView `json:"recentNodes"`
	Domains            []Bucket   `json:"domains"`
	SourceList         []Bucket   `json:"sourceList"`
	NodeRate           float64    `json:"nodeRate"`
	ChunkRate          float64    `json:"chunkRate"`
	LastChangeAt       time.Time  `json:"lastChangeAt"`
	SecondsSinceChange float64    `json:"secondsSinceChange"`
	AvgWeight          float64    `json:"avgWeight"`
}

type ProcessView struct {
	PID         int       `json:"pid"`
	PPID        int       `json:"ppid"`
	Args        []string  `json:"args"`
	CmdLine     string    `json:"cmdLine"`
	TTY         string    `json:"tty"`
	Cwd         string    `json:"cwd"`
	StartedAt   time.Time `json:"startedAt"`
	UptimeSec   float64   `json:"uptimeSec"`
	State       string    `json:"state"`
	CPUPercent  float64   `json:"cpuPercent"`
	RSSBytes    uint64    `json:"rssBytes"`
	Threads     int       `json:"threads"`
	IORead      uint64    `json:"ioRead"`
	IOWrite     uint64    `json:"ioWrite"`
	IOReadRate  float64   `json:"ioReadRate"`
	IOWriteRate float64   `json:"ioWriteRate"`
	Connections int       `json:"connections"`
	Established int       `json:"established"`
	Remotes     []string  `json:"remotes"`
	RunMatched  bool      `json:"runMatched"`
}

type QdrantView struct {
	OK          bool              `json:"ok"`
	LatencyMS   int64             `json:"latencyMs"`
	Error       string            `json:"error,omitempty"`
	Collections map[string]int    `json:"collections"`
	Statuses    map[string]string `json:"statuses"`
}

type SystemView struct {
	Load1             float64    `json:"load1"`
	CPUs              int        `json:"cpus"`
	MemUsedPct        float64    `json:"memUsedPct"`
	MemAvailableBytes uint64     `json:"memAvailableBytes"`
	UptimeSec         float64    `json:"uptimeSec"`
	Qdrant            QdrantView `json:"qdrant"`
	KaeDir            string     `json:"kaeDir"`
}

type Activity struct {
	T      time.Time `json:"t"`
	Kind   string    `json:"kind"`
	Title  string    `json:"title"`
	Detail string    `json:"detail,omitempty"`
	Tone   string    `json:"tone,omitempty"`
}

type Alert struct {
	ID       string    `json:"id"`
	Severity string    `json:"severity"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail,omitempty"`
	T        time.Time `json:"t"`
}

type Sample struct {
	T         time.Time `json:"t"`
	Nodes     int       `json:"nodes"`
	Chunks    int       `json:"chunks"`
	Anomalies int       `json:"anomalies"`
	CPU       float64   `json:"cpu"`
	RSS       uint64    `json:"rss"`
}

type Coverage struct {
	Available bool   `json:"available"`
	Detail    string `json:"detail"`
}

type State struct {
	GeneratedAt  time.Time           `json:"generatedAt"`
	Version      string              `json:"version"`
	IntervalSec  float64             `json:"intervalSec"`
	Run          *RunView            `json:"run"`
	Runs         []RunView           `json:"runs"`
	Process      *ProcessView        `json:"process"`
	ProcessCount int                 `json:"processCount"`
	System       SystemView          `json:"system"`
	Activity     []Activity          `json:"activity"`
	Alerts       []Alert             `json:"alerts"`
	Sparkline    []Sample            `json:"sparkline"`
	Reports      []ReportSummary     `json:"reports"`
	Coverage     map[string]Coverage `json:"coverage"`
	Live         *LiveView           `json:"live"`
}

type LiveView struct {
	RunID     string    `json:"runId"`
	Phase     string    `json:"phase"`
	Focus     string    `json:"focus"`
	Cycle     int       `json:"cycle"`
	Nodes     int       `json:"nodes"`
	Edges     int       `json:"edges"`
	Anomalies int       `json:"anomalies"`
	Sources   int       `json:"sources"`
	TopNodes  []string  `json:"topNodes"`
	Stable    bool      `json:"stable"`
	Thinking  string    `json:"thinking"`
	Output    string    `json:"output"`
	Report    string    `json:"report"`
	UpdatedAt time.Time `json:"updatedAt"`
	AgeSec    float64   `json:"ageSec"`
}

func NewCollector(cfg Config) *Collector {
	return &Collector{
		cfg:          cfg,
		qc:           NewQdrant(cfg.QdrantURL),
		subs:         make(map[chan []byte]struct{}),
		prevProc:     make(map[int]procSample),
		prevIO:       make(map[int]ioSample),
		runMeta:      make(map[string]*runMeta),
		seenNodes:    make(map[string]bool),
		seenChunks:   make(map[string]bool),
		knownReports: make(map[string]int64),
		reportCache:  make(map[string]reportCacheEntry),
	}
}

func (c *Collector) Run(ctx context.Context) {
	c.publish(c.Collect(ctx))
	ticker := time.NewTicker(c.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.publish(c.Collect(ctx))
		}
	}
}

func (c *Collector) SnapshotJSON() []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.stateJSON
}

func (c *Collector) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, 4)
	c.subMu.Lock()
	c.subs[ch] = struct{}{}
	c.subMu.Unlock()
	if initial := c.SnapshotJSON(); len(initial) > 0 {
		select {
		case ch <- initial:
		default:
		}
	}
	return ch, func() {
		c.subMu.Lock()
		if _, ok := c.subs[ch]; ok {
			delete(c.subs, ch)
			close(ch)
		}
		c.subMu.Unlock()
	}
}

func (c *Collector) publish(state State) {
	data, err := json.Marshal(state)
	if err != nil {
		return
	}
	c.mu.Lock()
	c.state = state
	c.stateJSON = data
	c.mu.Unlock()

	c.subMu.Lock()
	for ch := range c.subs {
		select {
		case ch <- data:
		default:
		}
	}
	c.subMu.Unlock()
}

func (c *Collector) Collect(ctx context.Context) State {
	now := time.Now()
	collectCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	qStart := time.Now()
	nodePoints, nodeErr := c.qc.scroll(collectCtx, collectionNodes, []string{
		"label", "domain", "run_id", "weight", "anomaly", "sources", "cycle",
	}, 5000)
	chunkPoints, chunkErr := c.qc.scroll(collectCtx, collectionChunks, []string{
		"source", "run_topic", "semantic_domain", "domain_confidence", "run_id",
	}, 5000)
	qLatency := time.Since(qStart).Milliseconds()
	counts := c.qc.counts(collectCtx)

	var qErr error
	if nodeErr != nil {
		qErr = nodeErr
	} else if chunkErr != nil {
		qErr = chunkErr
	}

	aggs := buildAggs(nodePoints, chunkPoints)

	for id, agg := range aggs {
		sig := runSignature(agg)
		meta := c.runMeta[id]
		if meta == nil {
			meta = &runMeta{firstSeen: now, lastChange: now}
			c.runMeta[id] = meta
		}
		if meta.sig != "" && meta.sig != sig {
			meta.lastChange = now
		}
		meta.sig = sig
	}

	procs := collectProcesses(c.prevProc, c.prevIO)
	var proc *procInfo
	if len(procs) > 0 {
		proc = procs[0]
	}

	selectedID := ""
	runMatched := false
	if proc != nil {
		selectedID = matchRunToProcess(proc, aggs)
		if agg := aggs[selectedID]; agg != nil {
			diff := proc.StartedAt.Sub(agg.Started)
			if diff > -6*time.Minute && diff < 6*time.Minute {
				runMatched = true
			}
		}
	}
	if selectedID == "" {
		selectedID = latestRunID(aggs)
	}

	var selected *runAgg
	if selectedID != "" {
		selected = aggs[selectedID]
	}

	live := c.readLive(now)
	if live != nil && selected != nil && live.RunID == selected.ID {
		if live.Cycle > selected.Cycle {
			selected.Cycle = live.Cycle
		}
	}

	activityProc := proc
	if !runMatched {
		activityProc = nil
	}
	c.updateActivity(selected, activityProc, now)

	var procView *ProcessView
	if proc != nil {
		procView = &ProcessView{
			PID: proc.PID, PPID: proc.PPID, Args: proc.Args, CmdLine: proc.CmdLine,
			TTY: proc.TTY, Cwd: proc.Cwd, StartedAt: proc.StartedAt,
			UptimeSec: proc.UptimeSec, State: proc.State, CPUPercent: round1(proc.CPUPercent),
			RSSBytes: proc.RSSBytes, Threads: proc.Threads, IORead: proc.IORead,
			IOWrite: proc.IOWrite, IOReadRate: mathRound(proc.IOReadRate),
			IOWriteRate: mathRound(proc.IOWriteRate), Connections: proc.Connections,
			Established: proc.Established, Remotes: proc.Remotes, RunMatched: runMatched,
		}
	}

	reports := scanReports(c.cfg.KaeDir, c.reportCache)

	var runView *RunView
	if selected != nil {
		meta := c.runMeta[selected.ID]
		viewProc := proc
		if !runMatched {
			viewProc = nil
		}
		view := c.buildRunView(selected, viewProc, now, true, meta, runMatched)
		applyReportFallback(&view, reports, now)
		if view.SeedSource == "report filename" && len(c.activity) > 0 && c.activity[0].Kind == "run" {
			c.activity[0].Title = "Attached to run: " + view.Seed
		}
		if live != nil && live.RunID == selected.ID {
			applyLive(&view, live)
		}
		runView = &view

		c.samples = append(c.samples, Sample{
			T: now, Nodes: view.Nodes, Chunks: view.Chunks, Anomalies: view.Anomalies,
			CPU: procCPU(proc), RSS: procRSS(proc),
		})
		if len(c.samples) > 900 {
			c.samples = c.samples[len(c.samples)-900:]
		}
		view.NodeRate, view.ChunkRate = computeRates(c.samples)
		runView = &view
	}

	runs := make([]RunView, 0, len(aggs))
	for _, agg := range aggs {
		meta := c.runMeta[agg.ID]
		isActive := agg.ID == selectedID && runMatched
		runProc := proc
		if !isActive {
			runProc = nil
		}
		runView := c.buildRunView(agg, runProc, now, false, meta, isActive)
		applyReportFallback(&runView, reports, now)
		runs = append(runs, runView)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].StartedAt.After(runs[j].StartedAt) })
	if len(runs) > 10 {
		runs = runs[:10]
	}

	c.detectNewReports(reports, now)

	qdrantView := QdrantView{
		OK: qErr == nil, LatencyMS: qLatency,
		Collections: make(map[string]int),
		Statuses:    make(map[string]string),
	}
	if qErr != nil {
		qdrantView.Error = qErr.Error()
	}
	for name, count := range counts {
		qdrantView.Collections[name] = count.Points
		if count.Status != "" {
			qdrantView.Statuses[name] = count.Status
		}
		if count.Error != "" && qdrantView.Error == "" {
			qdrantView.Error = count.Error
		}
	}

	stateLive := live
	if stateLive != nil && (selected == nil || stateLive.RunID != selected.ID) {
		stateLive = nil
	}

	state := State{
		GeneratedAt:  now,
		Version:      dashboardVersion,
		IntervalSec:  c.cfg.Interval.Seconds(),
		Run:          runView,
		Runs:         runs,
		Process:      procView,
		ProcessCount: len(procs),
		System:       systemView(qdrantView, c.cfg.KaeDir),
		Activity:     append([]Activity(nil), c.activity...),
		Sparkline:    downsample(c.samples, 180),
		Reports:      reports,
		Coverage:     coverageInfo(stateLive != nil),
		Live:         stateLive,
	}
	state.Alerts = buildAlerts(state, qErr, selected, now)
	return state
}

func (c *Collector) buildRunView(agg *runAgg, proc *procInfo, now time.Time, detailed bool, meta *runMeta, active bool) RunView {
	seed, seedSource := runSeed(agg, proc)
	view := RunView{
		ID: agg.ID, Seed: seed, SeedSource: seedSource,
		StartedAt: agg.Started, ElapsedSec: mathRound(now.Sub(agg.Started).Seconds()),
		Active: active, Cycle: agg.Cycle, Nodes: len(agg.Nodes),
		Anomalies: agg.AnomalyCount, Chunks: len(agg.Chunks),
		Topics: buckets(agg.TopicCount, 6), Domains: buckets(agg.DomainCount, 8),
		SourceList: buckets(agg.SourceCount, 8), Sources: len(agg.DistinctSources),
	}
	if len(agg.Nodes) > 0 {
		view.AvgWeight = round1(agg.WeightSum / float64(len(agg.Nodes)))
	}
	if meta != nil {
		view.LastChangeAt = meta.lastChange
		view.SecondsSinceChange = mathRound(now.Sub(meta.lastChange).Seconds())
	}
	if proc != nil && active {
		if cycles := procFlag(proc.Args, "--cycles"); cycles != "" {
			if n, err := strconv.Atoi(cycles); err == nil {
				view.MaxCycles = n
			}
		}
	}
	if view.MaxCycles > 0 {
		view.CyclesPct = mathRound(float64(view.Cycle) / float64(view.MaxCycles) * 100)
	}
	switch {
	case active:
		view.Status = "RUNNING"
	case proc != nil && view.SecondsSinceChange < 120:
		view.Status = "JUST FINISHED"
	default:
		view.Status = "FINISHED"
	}
	if detailed {
		view.TopNodes = topNodes(agg.Nodes, 12)
		view.RecentNodes = c.recentNodeViews(agg)
	}
	return view
}

func (c *Collector) recentNodeViews(agg *runAgg) []NodeView {
	byID := make(map[string]NodeView, len(agg.Nodes))
	for _, n := range agg.Nodes {
		byID[n.ID] = n
	}
	seen := make(map[string]bool)
	var out []NodeView
	for _, id := range c.recentNodes {
		if n, ok := byID[id]; ok && !seen[id] {
			out = append(out, n)
			seen[id] = true
		}
		if len(out) >= 10 {
			return out
		}
	}
	for _, n := range topNodes(agg.Nodes, 20) {
		if !seen[n.ID] {
			out = append(out, n)
			seen[n.ID] = true
		}
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func (c *Collector) updateActivity(agg *runAgg, proc *procInfo, now time.Time) {
	if agg == nil {
		return
	}
	if agg.ID != c.activeRunID {
		c.activeRunID = agg.ID
		c.seenNodes = make(map[string]bool, len(agg.Nodes))
		c.seenChunks = make(map[string]bool, len(agg.Chunks))
		c.recentNodes = nil
		c.samples = nil
		for _, n := range agg.Nodes {
			c.seenNodes[n.ID] = true
		}
		for _, ch := range agg.Chunks {
			c.seenChunks[ch.ID] = true
		}
		seed, _ := runSeed(agg, proc)
		c.addActivity(Activity{
			T: now, Kind: "run", Tone: "run",
			Title:  "Attached to run: " + seed,
			Detail: fmt.Sprintf("%s · %d nodes · %d passages · cycle %d", agg.ID, len(agg.Nodes), len(agg.Chunks), agg.Cycle),
		})
		return
	}

	var newNodes []NodeView
	for _, n := range agg.Nodes {
		if !c.seenNodes[n.ID] {
			c.seenNodes[n.ID] = true
			newNodes = append(newNodes, n)
		}
	}
	sort.Slice(newNodes, func(i, j int) bool { return newNodes[i].Weight > newNodes[j].Weight })
	for i, n := range newNodes {
		if i >= 8 {
			c.addActivity(Activity{
				T: now, Kind: "node", Tone: "node",
				Title:  fmt.Sprintf("+%d more concepts", len(newNodes)-8),
				Detail: fmt.Sprintf("cycle %d", agg.Cycle),
			})
			break
		}
		tone := "node"
		title := "Concept: " + n.Label
		if n.Anomaly {
			tone = "anomaly"
			title = "Anomaly: " + strings.TrimPrefix(n.Label, "[ANOMALY] ")
		}
		c.recentNodes = append([]string{n.ID}, c.recentNodes...)
		c.addActivity(Activity{
			T: now, Kind: "node", Tone: tone, Title: title,
			Detail: fmt.Sprintf("weight %.1f · %s · cycle %d", n.Weight, n.Domain, n.Cycle),
		})
	}

	newChunks := 0
	newDomains := make(map[string]int)
	newTopics := make(map[string]int)
	for _, ch := range agg.Chunks {
		if !c.seenChunks[ch.ID] {
			c.seenChunks[ch.ID] = true
			newChunks++
			if ch.Domain != "" {
				newDomains[ch.Domain]++
			}
			if ch.Topic != "" {
				newTopics[ch.Topic]++
			}
		}
	}
	if newChunks > 0 {
		c.addActivity(Activity{
			T: now, Kind: "chunk", Tone: "chunk",
			Title:  fmt.Sprintf("%d new passage%s", newChunks, plural(newChunks)),
			Detail: fmt.Sprintf("topics: %s · domains: %s", topKeys(newTopics, 3), topKeys(newDomains, 3)),
		})
	}
	if len(c.recentNodes) > 60 {
		c.recentNodes = c.recentNodes[:60]
	}
}

func (c *Collector) addActivity(a Activity) {
	c.activity = append([]Activity{a}, c.activity...)
	if len(c.activity) > 120 {
		c.activity = c.activity[:120]
	}
}

func (c *Collector) detectNewReports(reports []ReportSummary, now time.Time) {
	for _, report := range reports {
		modified := report.Modified.UnixNano()
		old, ok := c.knownReports[report.File]
		if !ok {
			c.knownReports[report.File] = modified
			if c.booted && now.Sub(report.Modified) < 10*time.Minute {
				c.addActivity(Activity{
					T: now, Kind: "report", Tone: "report",
					Title:  "Report saved: " + report.Seed,
					Detail: fmt.Sprintf("%d cycles · %d nodes · %d edges", report.Cycles, report.Nodes, report.Edges),
				})
			}
			continue
		}
		if old != modified && now.Sub(report.Modified) < 2*time.Minute {
			c.knownReports[report.File] = modified
			c.addActivity(Activity{
				T: now, Kind: "report", Tone: "report",
				Title:  "Report updated: " + report.Seed,
				Detail: fmt.Sprintf("%d cycles · %d nodes", report.Cycles, report.Nodes),
			})
		}
	}
	c.booted = true
}

func buildAggs(nodes []qdrantPoint, chunks []qdrantPoint) map[string]*runAgg {
	aggs := make(map[string]*runAgg)
	get := func(runID string) *runAgg {
		agg := aggs[runID]
		if agg == nil {
			agg = &runAgg{
				ID: runID, Started: runStart(runID),
				TopicCount: make(map[string]int), DomainCount: make(map[string]int),
				SourceCount:     make(map[string]int),
				DistinctSources: make(map[string]bool),
			}
			aggs[runID] = agg
		}
		return agg
	}
	for _, p := range nodes {
		runID := asString(p.Payload["run_id"])
		if runID == "" {
			continue
		}
		agg := get(runID)
		node := NodeView{
			ID:      fmt.Sprint(p.ID),
			Label:   asString(p.Payload["label"]),
			Domain:  asString(p.Payload["domain"]),
			Weight:  asFloat(p.Payload["weight"]),
			Anomaly: asBool(p.Payload["anomaly"]),
			Cycle:   asInt(p.Payload["cycle"]),
			Sources: asStringSlice(p.Payload["sources"]),
		}
		if node.Label == "" {
			node.Label = "(unnamed)"
		}
		agg.Nodes = append(agg.Nodes, node)
		agg.WeightSum += node.Weight
		if node.Anomaly {
			agg.AnomalyCount++
		}
		if node.Cycle > agg.Cycle {
			agg.Cycle = node.Cycle
		}
		if node.Domain != "" {
			agg.DomainCount[node.Domain]++
		}
	}
	for _, p := range chunks {
		runID := asString(p.Payload["run_id"])
		if runID == "" {
			continue
		}
		agg := get(runID)
		chunk := ChunkMeta{
			ID:         fmt.Sprint(p.ID),
			Source:     asString(p.Payload["source"]),
			Topic:      asString(p.Payload["run_topic"]),
			Domain:     asString(p.Payload["semantic_domain"]),
			Confidence: asFloat(p.Payload["domain_confidence"]),
		}
		agg.Chunks = append(agg.Chunks, chunk)
		if chunk.Topic != "" {
			agg.TopicCount[chunk.Topic]++
		}
		if chunk.Source != "" {
			agg.DistinctSources[chunk.Source] = true
			agg.SourceCount[sourceLabel(chunk.Source)]++
		}
		if chunk.Domain != "" {
			agg.DomainCount[chunk.Domain]++
		}
	}
	return aggs
}

func runSignature(agg *runAgg) string {
	return fmt.Sprintf("%d:%d:%d:%d:%.2f", len(agg.Nodes), len(agg.Chunks), agg.Cycle, agg.AnomalyCount, agg.WeightSum)
}

func runStart(id string) time.Time {
	ts := strings.TrimPrefix(id, "run_")
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sec <= 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

func latestRunID(aggs map[string]*runAgg) string {
	var best string
	var bestStart time.Time
	for id, agg := range aggs {
		if agg.Started.After(bestStart) {
			best, bestStart = id, agg.Started
		}
	}
	return best
}

func matchRunToProcess(proc *procInfo, aggs map[string]*runAgg) string {
	var best string
	bestDelta := 25 * time.Minute
	for id, agg := range aggs {
		if agg.Started.IsZero() {
			continue
		}
		diff := proc.StartedAt.Sub(agg.Started)
		if diff < -3*time.Minute || diff > 25*time.Minute {
			continue
		}
		delta := diff
		if delta < 0 {
			delta = -delta
		}
		if best == "" || delta < bestDelta {
			best, bestDelta = id, delta
		}
	}
	if best != "" {
		return best
	}
	return latestRunID(aggs)
}

func runSeed(agg *runAgg, proc *procInfo) (string, string) {
	if proc != nil {
		if seed := procFlag(proc.Args, "--seed"); seed != "" {
			return seed, "process args"
		}
	}
	if len(agg.TopicCount) == 0 {
		return "(autonomous)", "no topic yet"
	}
	return topKey(agg.TopicCount), "ingested topics"
}

func computeRates(samples []Sample) (nodeRate, chunkRate float64) {
	if len(samples) < 2 {
		return 0, 0
	}
	last := samples[len(samples)-1]
	cutoff := last.T.Add(-5 * time.Minute)
	first := samples[len(samples)-1]
	for i := len(samples) - 1; i >= 0; i-- {
		if samples[i].T.Before(cutoff) {
			break
		}
		first = samples[i]
	}
	dt := last.T.Sub(first.T).Seconds()
	if dt < 5 {
		return 0, 0
	}
	nodeRate = float64(last.Nodes-first.Nodes) / dt * 60
	chunkRate = float64(last.Chunks-first.Chunks) / dt * 60
	if nodeRate < 0 {
		nodeRate = 0
	}
	if chunkRate < 0 {
		chunkRate = 0
	}
	return round1(nodeRate), round1(chunkRate)
}

func buildAlerts(state State, qErr error, selected *runAgg, now time.Time) []Alert {
	var alerts []Alert
	if qErr != nil {
		alerts = append(alerts, Alert{
			ID: "qdrant", Severity: "critical", T: now,
			Title: "Qdrant is unreachable", Detail: qErr.Error(),
		})
	}
	if state.Process == nil {
		detail := "Start KAE with ./kae to collect live data."
		if state.Run != nil {
			detail = fmt.Sprintf("Last run %s last changed %s ago.", state.Run.Seed, humanDuration(time.Duration(state.Run.SecondsSinceChange)*time.Second))
		}
		alerts = append(alerts, Alert{
			ID: "process", Severity: "info", T: now,
			Title: "KAE is not running", Detail: detail,
		})
	} else if !state.Process.RunMatched && qErr == nil {
		alerts = append(alerts, Alert{
			ID: "match", Severity: "info", T: now,
			Title:  "Waiting for the active run to write data",
			Detail: "A KAE process is alive; showing the most recent run graph until new points arrive.",
		})
	}
	if state.Run != nil && selected != nil {
		if state.Run.Active && state.Run.SecondsSinceChange > 300 {
			alerts = append(alerts, Alert{
				ID: "stagnation", Severity: "warning", T: now,
				Title:  fmt.Sprintf("No graph updates for %s", humanDuration(time.Duration(state.Run.SecondsSinceChange)*time.Second)),
				Detail: "This can be a long LLM phase. If it persists, the run may be stagnating.",
			})
		}
		if state.Run.Anomalies > 0 {
			alerts = append(alerts, Alert{
				ID: "anomalies", Severity: "info", T: now,
				Title:  fmt.Sprintf("%d anomaly node%s flagged", state.Run.Anomalies, plural(state.Run.Anomalies)),
				Detail: "Anomaly nodes are high-contradiction concepts found in the source material.",
			})
		}
	}
	if len(state.Reports) > 0 && now.Sub(state.Reports[0].Modified) < 15*time.Minute {
		alerts = append(alerts, Alert{
			ID: "report", Severity: "success", T: state.Reports[0].Modified,
			Title:  "Report saved: " + state.Reports[0].Seed,
			Detail: fmt.Sprintf("%s (%s)", state.Reports[0].File, humanBytes(state.Reports[0].Size)),
		})
	}
	rank := map[string]int{"critical": 0, "warning": 1, "info": 2, "success": 3}
	sort.SliceStable(alerts, func(i, j int) bool { return rank[alerts[i].Severity] < rank[alerts[j].Severity] })
	if len(alerts) > 6 {
		alerts = alerts[:6]
	}
	return alerts
}

func systemView(qdrant QdrantView, kaeDir string) SystemView {
	view := SystemView{Qdrant: qdrant, CPUs: runtime.NumCPU(), KaeDir: kaeDir}
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			view.Load1, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		var total, available uint64
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			val, _ := strconv.ParseUint(fields[1], 10, 64)
			switch fields[0] {
			case "MemTotal:":
				total = val * 1024
			case "MemAvailable:":
				available = val * 1024
			}
		}
		view.MemAvailableBytes = available
		if total > 0 {
			view.MemUsedPct = round1(float64(total-available) / float64(total) * 100)
		}
	}
	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 0 {
			view.UptimeSec, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	return view
}

func coverageInfo(liveAvailable bool) map[string]Coverage {
	return map[string]Coverage{
		"nodes":      {true, "Live graph nodes, weights, domains and anomaly flags from Qdrant."},
		"passages":   {true, "Live ingested passages and their source / semantic domain."},
		"anomalies":  {true, "Anomaly-tagged nodes as they are written each cycle."},
		"process":    {true, "CPU, RSS, threads, IO and LLM connections from /proc."},
		"reports":    {true, "Markdown reports already written to disk; a live run saves on exit."},
		"phase":      {liveAvailable, liveCoverageDetail(liveAvailable, "The current TUI phase is only in engine memory. Restart KAE with --live-state to stream it.")},
		"thinking":   {liveAvailable, liveCoverageDetail(liveAvailable, "R1 thinking streams to the TUI only. Restart KAE with --live-state to mirror it here.")},
		"edges":      {liveAvailable, liveCoverageDetail(liveAvailable, "Edges live in memory and are saved only with --save-graph or the final report.")},
		"liveReport": {liveAvailable, liveCoverageDetail(liveAvailable, "The report accumulates in memory. Restart KAE with --live-state to stream it.")},
	}
}

func topNodes(nodes []NodeView, limit int) []NodeView {
	out := append([]NodeView(nil), nodes...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Weight == out[j].Weight {
			return out[i].Label < out[j].Label
		}
		return out[i].Weight > out[j].Weight
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func buckets(counts map[string]int, limit int) []Bucket {
	out := make([]Bucket, 0, len(counts))
	for name, count := range counts {
		out = append(out, Bucket{Name: name, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Name < out[j].Name
		}
		return out[i].Count > out[j].Count
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func downsample(samples []Sample, max int) []Sample {
	if len(samples) <= max {
		return append([]Sample(nil), samples...)
	}
	step := float64(len(samples)) / float64(max)
	out := make([]Sample, 0, max)
	for i := 0; i < max; i++ {
		out = append(out, samples[int(float64(i)*step)])
	}
	out[len(out)-1] = samples[len(samples)-1]
	return out
}

func sourceLabel(source string) string {
	if strings.Contains(source, "://") {
		if u, err := url.Parse(source); err == nil && u.Host != "" {
			return strings.TrimPrefix(u.Host, "www.")
		}
	}
	if len(source) > 44 {
		return source[:41] + "..."
	}
	return source
}

func topKey(counts map[string]int) string {
	b := buckets(counts, 1)
	if len(b) == 0 {
		return "(autonomous)"
	}
	return b[0].Name
}

func topKeys(counts map[string]int, limit int) string {
	b := buckets(counts, limit)
	if len(b) == 0 {
		return "none"
	}
	parts := make([]string, len(b))
	for i, item := range b {
		parts[i] = fmt.Sprintf("%s (%d)", item.Name, item.Count)
	}
	return strings.Join(parts, ", ")
}

func procCPU(proc *procInfo) float64 {
	if proc == nil {
		return 0
	}
	return round1(proc.CPUPercent)
}

func procRSS(proc *procInfo) uint64 {
	if proc == nil {
		return 0
	}
	return proc.RSSBytes
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func asFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return 0
}

func asInt(v any) int {
	return int(asFloat(v))
}

func asBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func asStringSlice(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, asString(item))
	}
	return out
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}

func mathRound(v float64) float64 {
	if v < 0 {
		return 0
	}
	return round1(v)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func humanDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func (c *Collector) readLive(now time.Time) *LiveView {
	state, err := telemetry.Read(c.cfg.LiveState)
	if err != nil {
		return nil
	}
	age := now.Sub(state.GeneratedAt)
	if age < 0 {
		age = 0
	}
	if age > 15*time.Second {
		return nil
	}
	return &LiveView{
		RunID: state.RunID, Phase: state.Phase, Focus: state.Focus,
		Cycle: state.Cycle, Nodes: state.Nodes, Edges: state.Edges,
		Anomalies: state.Anomalies, Sources: state.Sources, TopNodes: state.TopNodes,
		Stable: state.Stable, Thinking: state.Thinking, Output: state.Output,
		Report: state.Report, UpdatedAt: state.GeneratedAt, AgeSec: mathRound(age.Seconds()),
	}
}

func applyLive(view *RunView, live *LiveView) {
	if live.Cycle > view.Cycle {
		view.Cycle = live.Cycle
	}
	if live.Nodes > view.Nodes {
		view.Nodes = live.Nodes
	}
	view.Edges = live.Edges
	if live.Anomalies > view.Anomalies {
		view.Anomalies = live.Anomalies
	}
	if live.Sources > view.Sources {
		view.Sources = live.Sources
	}
	if live.Stable {
		view.Active = false
		view.Status = "STABLE"
	}
}

func liveCoverageDetail(available bool, missing string) string {
	if available {
		return "Streaming from engine telemetry; includes data the TUI keeps in memory."
	}
	return missing
}

func applyReportFallback(view *RunView, reports []ReportSummary, now time.Time) {
	best := reportForRun(view, reports)
	if best == nil {
		return
	}
	if view.SeedSource != "process args" {
		view.Seed = best.Seed
		view.SeedSource = "report filename"
	}
	if view.Edges == 0 {
		view.Edges = best.Edges
	}
	if !view.Active && best.Modified.After(view.StartedAt) {
		view.ElapsedSec = mathRound(best.Modified.Sub(view.StartedAt).Seconds())
		view.LastChangeAt = best.Modified
		view.SecondsSinceChange = mathRound(now.Sub(best.Modified).Seconds())
	}
}

func reportForRun(view *RunView, reports []ReportSummary) *ReportSummary {
	var byCycles *ReportSummary
	bestCycleDiff := 99
	var byTime *ReportSummary
	for i := range reports {
		report := &reports[i]
		if report.Modified.Before(view.StartedAt.Add(-2 * time.Minute)) {
			continue
		}
		if report.Modified.After(view.StartedAt.Add(24 * time.Hour)) {
			continue
		}
		if byTime == nil || report.Modified.After(byTime.Modified) {
			byTime = report
		}
		diff := report.Cycles - view.Cycle
		if diff < 0 {
			diff = -diff
		}
		if diff <= 3 && diff < bestCycleDiff {
			byCycles = report
			bestCycleDiff = diff
		}
	}
	if byCycles != nil {
		return byCycles
	}
	return byTime
}

package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/meistro57/kae/internal/agent"
	"github.com/meistro57/kae/internal/anomaly"
	"github.com/meistro57/kae/internal/config"
	"github.com/meistro57/kae/internal/dashboard"
	"github.com/meistro57/kae/internal/metagraph"
	"github.com/meistro57/kae/internal/report"
	"github.com/meistro57/kae/internal/store"
	"github.com/meistro57/kae/internal/ui"
)

// version is set at build time: -X main.version=v1.2.0.
var version = "dev"

func main() {
	// ── Core flags ─────────────────────────────────────────────────────────────
	showVersion := flag.Bool("version", false, "Print version and exit")
	model := flag.String("model", "deepseek/deepseek-v4-pro",
		`Primary reasoning model.  Accepts "provider:model" syntax:
  openrouter:deepseek/deepseek-v4-pro   (default)
  anthropic:claude-opus-4-6
  openai:gpt-4o
  gemini:gemini-2.5-flash
  ollama:llama3.1`)
	fast := flag.String("fast", "google/gemini-2.5-flash",
		"Fast model for bulk passes (same provider:model syntax)")
	cycles := flag.Int("cycles", 0,
		"Max cycles — 0 means run until graph stabilizes")
	seed := flag.String("seed", "",
		"Optional seed topic — leave empty for autonomous start")
	arxivCats := flag.String("arxiv-categories", "",
		"Comma-separated arXiv categories to ingest, overriding the built-in list.\n"+
			"Example: math.MG,math.CO,math.GT for convex/metric geometry.\n"+
			"Leave empty to use the default (physics/biology/AI oriented).")
	arxivMax := flag.Int("arxiv-max-per-cat", 1,
		"Max papers fetched per arXiv category per ingest phase")
	shared := flag.Bool("shared", false,
		"Use shared memory across runs")
	resumeGraph := flag.String("resume-graph", "",
		"Optional path to a saved graph JSON snapshot to resume from")
	saveGraphPath := flag.String("save-graph", "",
		"Optional path to save graph JSON snapshot on exit")
	liveStatePath := flag.String("live-state", os.Getenv("KAE_LIVE_STATE"),
		"Optional path for a live JSON telemetry snapshot read by kae-dash (env: KAE_LIVE_STATE)")
	discourseURL := flag.String("discourse-url", "",
		"Discourse base URL; enables streaming each cycle report to a forum thread (env: DISCOURSE_URL)")
	discourseKey := flag.String("discourse-api-key", "",
		"Discourse API key used for streaming (env: DISCOURSE_API_KEY)")
	discourseUsername := flag.String("discourse-username", "",
		"Discourse API username for streaming (env: DISCOURSE_API_USERNAME, default: system)")
	discourseCategory := flag.Int("discourse-category", 0,
		"Discourse category id for the run topic (env: DISCOURSE_CATEGORY)")
	discourseTopic := flag.Int("discourse-topic", 0,
		"Existing Discourse topic id to append cycle posts to (env: DISCOURSE_TOPIC_ID)")
	debug := flag.Bool("debug", false,
		"Log debug output to debug.log")
	headless := flag.Bool("headless", false,
		"Run without TUI (for scripts/MCP servers)")
	dashboardMode := flag.Bool("dashboard", false,
		"Run headless and serve a live web dashboard")
	dashboardAddr := flag.String("dashboard-addr", "127.0.0.1:8890",
		"Address for the live dashboard HTTP server")
	autoRestart := flag.Bool("auto-restart", false,
		"Save report and restart automatically when the graph stagnates")

	// ── Ensemble flags (Tier 1.1) ──────────────────────────────────────────────
	ensembleMode := flag.Bool("ensemble", false,
		"Enable multi-model ensemble reasoning")
	ensembleModels := flag.String("models", "",
		`Comma-separated list of models for ensemble mode.
  Example: --models "anthropic:claude-opus-4-6,openai:gpt-4o,gemini:gemini-2.5-flash"`)

	// ── Run controller flags (Tier 1.2) ───────────────────────────────────────
	noveltyThreshold := flag.Float64("novelty-threshold", 0.05,
		"New-nodes/total ratio below which a cycle counts as stagnant")
	stagnationWindow := flag.Int("stagnation-window", 3,
		"Consecutive stagnant cycles before auto-stop")
	branchThreshold := flag.Float64("branch-threshold", 0.7,
		"Ensemble controversy score above which a branch is triggered")
	maxBranches := flag.Int("max-branches", 4,
		"Maximum auto-branches per run (0 = unlimited)")

	// ── Meta-analysis flags (Tier 1.3) ────────────────────────────────────────
	analyze := flag.Bool("analyze", false,
		"Run cross-run anomaly meta-analysis instead of a new archaeology run")
	minRuns := flag.Int("min-runs", 2,
		"Minimum distinct runs for a cluster to appear in meta-analysis")

	// ── Citation crawl flags (Tier 2) ─────────────────────────────────────────
	noCiteCrawl := flag.Bool("no-cite-crawl", false,
		"Disable automatic citation crawl when anomalies are detected")
	citationThreshold := flag.Float64("citation-threshold", 0.5,
		"Minimum anomaly score (0–1) to trigger a background citation crawl")

	// ── Tier 2 flags ───────────────────────────────────────────────────────────
	showAttractors := flag.Bool("attractors", false,
		"Print attractor report from persistent meta-graph and exit")
	attractorMinRuns := flag.Int("attractor-min-runs", 3,
		"Minimum run occurrences for a concept to be flagged as an attractor")
	domainAnalysis := flag.Bool("domain-analysis", false,
		"Print domain bridge/moat analysis from meta-graph and exit")
	noMetaGraph := flag.Bool("no-meta-graph", false,
		"Skip updating the persistent meta-graph after this run")

	flag.Parse()

	if *showVersion {
		fmt.Printf("kae %s\n", version)
		return
	}

	if *debug {
		f, err := tea.LogToFile("debug.log", "kae")
		if err != nil {
			fmt.Fprintln(os.Stderr, "could not open debug log:", err)
			os.Exit(1)
		}
		defer f.Close()
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}

	// Apply flag overrides
	cfg.Model = *model
	cfg.FastModel = *fast
	cfg.MaxCycles = *cycles
	cfg.Seed = *seed
	cfg.SharedMemory = *shared
	if *arxivCats != "" {
		for _, c := range strings.Split(*arxivCats, ",") {
			if c = strings.TrimSpace(c); c != "" {
				cfg.ArxivCategories = append(cfg.ArxivCategories, c)
			}
		}
	}
	cfg.ArxivMaxPerCat = *arxivMax
	cfg.ResumeGraphPath = *resumeGraph
	cfg.SaveGraphPath = *saveGraphPath
	cfg.LiveStatePath = *liveStatePath

	if *discourseURL != "" {
		cfg.DiscourseURL = *discourseURL
	}
	if *discourseKey != "" {
		cfg.DiscourseAPIKey = *discourseKey
	}
	if *discourseUsername != "" {
		cfg.DiscourseUsername = *discourseUsername
	}
	if *discourseCategory > 0 {
		cfg.DiscourseCategory = *discourseCategory
	}
	if *discourseTopic > 0 {
		cfg.DiscourseTopicID = *discourseTopic
	}

	cfg.EnsembleMode = *ensembleMode
	if *ensembleModels != "" {
		for _, m := range strings.Split(*ensembleModels, ",") {
			m = strings.TrimSpace(m)
			if m != "" {
				cfg.EnsembleModels = append(cfg.EnsembleModels, m)
			}
		}
	}

	cfg.NoveltyThreshold = *noveltyThreshold
	cfg.StagnationWindow = *stagnationWindow
	cfg.BranchThreshold = *branchThreshold
	cfg.MaxBranches = *maxBranches

	cfg.RunAnalysis = *analyze
	cfg.MinAnalysisRuns = *minRuns

	if *noCiteCrawl {
		cfg.CiteCrawlEnabled = false
	}
	cfg.CitationAnomalyThreshold = *citationThreshold

	// ── Meta-analysis mode ─────────────────────────────────────────────────────
	if cfg.RunAnalysis {
		runMetaAnalysis(cfg)
		return
	}

	// ── Tier 2: attractor / domain-analysis modes ──────────────────────────────
	if *showAttractors {
		qdrant := store.NewClient(cfg.QdrantURL)
		md, err := metagraph.AttractorReport(qdrant, *attractorMinRuns)
		if err != nil {
			fmt.Fprintln(os.Stderr, "attractor report error:", err)
			os.Exit(1)
		}
		fmt.Print(md)
		return
	}
	if *domainAnalysis {
		qdrant := store.NewClient(cfg.QdrantURL)
		nodes, err := qdrant.GetAllMetaNodes(0)
		if err != nil {
			fmt.Fprintln(os.Stderr, "meta-graph fetch error:", err)
			os.Exit(1)
		}
		fmt.Print(metagraph.DomainBoundaryReport(nodes))
		return
	}

	// Require at least one provider key for a normal run
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintln(os.Stderr, "Set OPENROUTER_API_KEY, ANTHROPIC_API_KEY, OPENAI_API_KEY, or GEMINI_API_KEY")
		os.Exit(1)
	}

	// ── Normal archaeology run (with optional auto-restart on stagnation) ─────
	runNum := 0
	for {
		runNum++
		if runNum > 1 {
			fmt.Fprintf(os.Stderr, "\n─── Auto-restart #%d ───\n\n", runNum)
		}

		eng := agent.NewEngine(cfg)

		if *dashboardMode {
			if err := runDashboard(eng, cfg, *dashboardAddr); err != nil {
				fmt.Fprintln(os.Stderr, "dashboard error:", err)
				os.Exit(1)
			}
		} else if *headless {
			runHeadless(eng, cfg)
		} else {
			app := ui.NewApp(eng)

			p := tea.NewProgram(app,
				tea.WithAltScreen(),
				tea.WithMouseCellMotion(),
			)

			if _, err := p.Run(); err != nil {
				fmt.Fprintln(os.Stderr, "UI error:", err)
				os.Exit(1)
			}
		}

		saveReport(eng)
		saveGraph(eng, cfg.SaveGraphPath)
		if !*noMetaGraph {
			fmt.Fprintln(os.Stderr, "Updating meta-graph...")
			qdrant := store.NewClient(cfg.QdrantURL)
			merged, created, err := metagraph.MergeRun(qdrant, eng.RunID(), *attractorMinRuns)
			if err != nil {
				fmt.Fprintf(os.Stderr, "meta-graph merge error: %v\n", err)
			} else {
				fmt.Fprintf(os.Stderr, "✅ Meta-graph updated: %d merged, %d new concepts\n", merged, created)
			}
		}

		if *autoRestart && eng.StoppedByStagnation() {
			fmt.Fprintln(os.Stderr, "Stagnation detected — restarting fresh run...")
			continue
		}
		break
	}
}

// runMetaAnalysis performs cross-run anomaly clustering and prints a report.
func runMetaAnalysis(cfg *config.Config) {
	qdrant := store.NewClient(cfg.QdrantURL)
	ma := anomaly.NewMetaAnalyzer(qdrant, cfg.MinAnalysisRuns)

	fmt.Fprintf(os.Stderr, "Fetching anomaly nodes from Qdrant at %s...\n", cfg.QdrantURL)
	clusters, err := ma.FindConvergentHeresies()
	if err != nil {
		fmt.Fprintln(os.Stderr, "meta-analysis error:", err)
		os.Exit(1)
	}

	md := anomaly.Report(clusters, cfg.Seed)

	// Write markdown
	base := report.BuildBaseFilename("meta_analysis", time.Now())
	mdPath, htmlPath := report.ArtifactPaths(base)

	if err := report.SaveMarkdown(mdPath, md); err != nil {
		fmt.Fprintln(os.Stderr, "could not save markdown:", err)
	} else {
		fmt.Println("meta-analysis saved:", mdPath)
	}

	if err := report.SaveHTML(htmlPath, "KAE Meta-Analysis — Convergent Heresies", md); err != nil {
		fmt.Fprintln(os.Stderr, "could not save HTML:", err)
	} else {
		fmt.Println("html saved:", htmlPath)
	}

	fmt.Print(md)
}

func runHeadless(eng *agent.Engine, cfg *config.Config) {
	// Start the engine
	eng.Start()

	// Listen to events and print progress
	events := eng.Events()

	fmt.Fprintf(os.Stderr, "KAE headless run started (max cycles: %d)\n", cfg.MaxCycles)
	if cfg.Seed != "" {
		fmt.Fprintf(os.Stderr, "Seed: %s\n", cfg.Seed)
	}

	for ev := range events {
		if ev.Err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", ev.Err)
			continue
		}

		// Print phase changes
		if ev.Phase != "" {
			fmt.Fprintf(os.Stderr, "[%s] %s\n", ev.Phase, ev.Focus)
		}

		// Print thinking output as it arrives
		if ev.ThinkChunk != "" {
			fmt.Fprint(os.Stderr, ev.ThinkChunk)
		}

		// Print regular output
		if ev.OutputChunk != "" {
			fmt.Fprint(os.Stderr, ev.OutputChunk)
		}

		// Print report updates
		if ev.ReportLine != "" {
			fmt.Fprintln(os.Stderr, ev.ReportLine)
		}

		// The engine emits PhaseStable when it is done: max cycles reached or
		// the graph stagnated. Do NOT stop on GraphSnap.Cycles >= max here —
		// the snapshot increments at the start of a cycle, so that check ended
		// the run during the first event of the final cycle and killed the
		// ingestion before it could write anything.
		if runComplete(ev) {
			fmt.Fprintln(os.Stderr, "Run complete")
			break
		}
	}

	// Give engine a moment to finish
	time.Sleep(100 * time.Millisecond)
	fmt.Fprintln(os.Stderr, "Headless run finished")
}

func saveReport(eng *agent.Engine) {
	reportBody := eng.Report()
	if strings.TrimSpace(reportBody) == "" {
		return
	}

	base := report.BuildBaseFilename(eng.Focus(), time.Now())
	mdPath, htmlPath := report.ArtifactPaths(base)

	if err := report.SaveMarkdown(mdPath, reportBody); err != nil {
		fmt.Fprintln(os.Stderr, "could not save markdown report:", err)
		return
	}
	fmt.Println("report saved:", mdPath)

	title := fmt.Sprintf("KAE Run Report — %s", eng.Focus())
	if strings.TrimSpace(eng.Focus()) == "" {
		title = "KAE Run Report"
	}
	if err := report.SaveHTML(htmlPath, title, reportBody); err != nil {
		fmt.Fprintln(os.Stderr, "could not save html report:", err)
		return
	}
	fmt.Println("html report saved:", htmlPath)
}

func mergeMetaGraph(runID, qdrantURL string, attractorMinRuns int) {
	qdrant := store.NewClient(qdrantURL)
	merged, created, err := metagraph.MergeRun(qdrant, runID, attractorMinRuns)
	if err != nil {
		fmt.Fprintf(os.Stderr, "meta-graph merge error: %v\n", err)
		return
	}
	fmt.Fprintf(os.Stderr, "meta-graph updated: %d merged, %d new concepts\n", merged, created)
}

func saveGraph(eng *agent.Engine, path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	if err := eng.SaveGraph(path); err != nil {
		fmt.Fprintln(os.Stderr, "could not save graph snapshot:", err)
		return
	}
	fmt.Println("graph snapshot saved:", path)
}

// runComplete reports whether the engine has finished. Completion is a phase,
// not a cycle counter: GraphSnap.Cycles increments at the start of a cycle, so
// treating `cycles >= max` as completion stops the run mid-cycle.
func runComplete(ev agent.Event) bool {
	return ev.Phase == agent.PhaseStable
}

// runDashboard runs the engine headless while streaming its events to a live
// web dashboard over Server-Sent Events. The dashboard stays up for the whole
// run; when the engine settles it closes the stream and returns so the caller
// can save the report and merge the meta-graph.
func runDashboard(eng *agent.Engine, cfg *config.Config, addr string) error {
	broker := dashboard.NewBroker()
	go func() { _ = dashboard.Serve(addr, broker) }()

	eng.Start()

	for ev := range eng.Events() {
		broker.Publish(ev)
		if ev.Err != nil {
			broker.Close()
			return ev.Err
		}
		// Completion is signalled by PhaseStable. A cycle counter is not a
		// completion signal: it increments before the cycle runs, so acting on
		// it here stopped the dashboard as the final cycle began.
		if runComplete(ev) {
			broker.Close()
			// Keep the server up briefly so a late-refreshing viewer still gets the
			// index page, then allow main loop to continue.
			time.Sleep(2 * time.Second)
			return nil
		}
	}
	return nil
}

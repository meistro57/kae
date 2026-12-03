# 🧠 Knowledge Archaeology Engine (KAE)
<img width="628" height="641" alt="image" src="https://github.com/user-attachments/assets/846e587b-9388-4ced-9953-4e0b4b43c434" />

> *An autonomous agent that ingests human knowledge, follows contradictions without flinching, and builds a model of what the data actually points to — not what consensus says.*

---
<img width="2409" height="1762" alt="image" src="https://github.com/user-attachments/assets/a485885d-a69c-4e39-a592-303a963bc9bf" />


## What It Does

KAE is a self-directing CLI agent that:

1. **Chooses its own starting point** — no human bias injected at seed (unless you want to)
2. **Ingests knowledge** from Wikipedia, arxiv, Project Gutenberg, and the open web
3. **Thinks visibly** — DeepSeek R1's `<think>` blocks stream live to your terminal in real time
4. **Builds a knowledge graph** — concepts as nodes, relationships as edges, weighted by evidence
5. **Flags anomalies** — where mainstream consensus goes silent, contradicts itself, or suspiciously avoids a thread
6. **Generates a living report** — builds as it runs, saves automatically on exit

<img width="873" height="1563" alt="image" src="https://github.com/user-attachments/assets/764c012e-8af9-4c54-9e65-c2f47f951eaf" />

The hypothesis: if you feed it everything and let it run unbiased, it arrives at the same place the outliers, mystics, and fringe researchers already are. But this time with receipts.

---

## Ecosystem

```
KAE  (Knowledge Archaeology Engine)
 └── ingests broad human knowledge (Wikipedia, arXiv, Gutenberg, web)
 └── builds a knowledge graph — nodes, edges, anomalies
 └── embeds and deposits into Qdrant → kae_chunks (text) + kae_nodes (graph)

KAE LENS
 └── event-driven: reads kae_chunks, fires when new points appear
 └── adaptive density assessment → variable search width
 └── LLM reasoning (DeepSeek R1 / Gemini Flash via OpenRouter)
 └── writes findings back to Qdrant → kae_lens_findings
 └── live dashboard: TUI (Bubbletea) + Web (SSE, port 8080)

KAE ANALYZER
 └── CLI for post-run inspection: runs, anomalies, convergence, search, export

KAE FORENSICS
 └── scans any Qdrant collection for data quality anomalies
 └── detects missing payload fields and zero-magnitude (un-embedded) vectors
 └── repairs in place: re-embeds via OpenAI and upserts corrected vectors
 └── dry-run by default; --repair to apply fixes

KAE MCP SERVER
 └── exposes KAE + Qdrant to any MCP-compatible AI assistant
```

---

## Requirements

- Go 1.22+
- At least one LLM provider API key (see table below)
- Docker (optional — for Qdrant vector memory via `setup.sh`)

```bash
# Install Go on WSL2/Ubuntu
sudo apt install golang-go

# Verify
go version
```

---

## Supported LLM Providers

KAE supports five backends via a unified `provider:model` syntax:

| Provider | Prefix | Key env var |
|---|---|---|
| [OpenRouter](https://openrouter.ai) | `openrouter:` (default, bare names also work) | `OPENROUTER_API_KEY` |
| [Anthropic](https://console.anthropic.com) | `anthropic:` | `ANTHROPIC_API_KEY` |
| [OpenAI](https://platform.openai.com) | `openai:` | `OPENAI_API_KEY` |
| [Google Gemini](https://aistudio.google.com) | `gemini:` | `GEMINI_API_KEY` |
| [Ollama](https://ollama.ai) (local) | `ollama:` | `OLLAMA_URL` (optional, defaults to localhost:11434) |

---

## Setup

```bash
# Clone or copy the project
cd kae

# Run the setup script — installs Go deps, builds binary, starts Qdrant v1.19.1 via Docker
./setup.sh

# Copy the generated .env and fill in your keys
```

`.env` reference:

```env
# At least one provider key is required
OPENROUTER_API_KEY=your_key_here
ANTHROPIC_API_KEY=your_key_here
OPENAI_API_KEY=your_key_here
GEMINI_API_KEY=your_key_here

# Local Ollama — defaults to http://localhost:11434
OLLAMA_URL=http://localhost:11434

# Optional — Qdrant vector memory (setup.sh starts this automatically)
QDRANT_URL=http://localhost:6333

# Embeddings — required for ingestion (OpenAI-compatible endpoint).
# Defaults to OpenRouter's google/gemini-embedding-2 (3072 dims).
# EMBEDDINGS_KEY falls back to OPENROUTER_API_KEY.
EMBEDDINGS_URL=https://openrouter.ai/api/v1/embeddings
EMBEDDINGS_KEY=your_key_here
EMBEDDINGS_MODEL=google/gemini-embedding-2
# Must match the collection's vector size or writes are refused.
EMBEDDINGS_DIM=3072

# Optional — per-run embed/upsert checkpoints for resumable ingestion
KAE_CHECKPOINT_DIR=.kae-checkpoints

# Optional — CORE open-access full-text papers (core.ac.uk/services/api)
# Without this key CORE is silently skipped; all other sources still run
CORE_API_KEY=your_core_key_here
```

---

## Usage

```bash
# Fully autonomous — agent picks its own seed
go run .

# Seed it yourself
go run . --seed "observer effect"

# Use any provider:model
go run . --model "anthropic:claude-opus-4-6"
go run . --model "openai:gpt-4o"
go run . --model "gemini:gemini-2.5-flash"
go run . --model "ollama:llama3.1"

# Ensemble mode — fan out to multiple providers, measure disagreement
go run . --ensemble --models "anthropic:claude-opus-4-6,openai:gpt-4o,gemini:gemini-2.5-flash"

# Auto-stop when the graph stagnates (no new nodes for N cycles)
go run . --novelty-threshold 0.05 --stagnation-window 5

# Auto-restart on stagnation — saves report then starts a fresh run automatically
go run . --auto-restart
go run . --auto-restart --seed "consciousness"   # keep the same seed each restart
go run . --auto-restart --headless               # headless + auto-restart (good for overnight runs)

# Auto-branch on high model controversy
go run . --ensemble --models "..." --branch-threshold 0.7 --max-branches 4

# Cross-run meta-analysis — find "convergent heresies" across past runs
go run . --analyze --min-runs 3

# Tier 2: show attractor concepts (emerged in 3+ independent runs)
go run . --attractors --attractor-min-runs 3

# Tier 2: domain bridge/moat analysis from persistent meta-graph
go run . --domain-analysis

# Tier 2: skip updating the meta-graph for this run
go run . --no-meta-graph --seed "quick test"

# Tier 2: citation crawl — automatically fires when a high-anomaly concept is detected
# Fetches suppressed lineages from Semantic Scholar and expands their citation chains
go run . --citation-threshold 0.6   # only crawl when anomaly score >= 0.6 (default 0.5)
go run . --no-cite-crawl            # disable citation crawl entirely

# Limit cycles
go run . --cycles 50

# Resume from previous graph snapshot
go run . --resume-graph graph_snapshot.json --cycles 25

# Save current graph snapshot on exit
go run . --save-graph graph_snapshot.json

# Search across all previous runs (default: isolated to current run)
go run . --shared

# Headless mode (no TUI — for scripts and MCP)
go run . --headless --seed "consciousness" --cycles 5

# Debug mode (tail -f debug.log in a second terminal)
go run . --debug

# Build a binary
go build -o kae .
./kae --seed "consciousness"
```

---

## Terminal UI

```
╔══════════════════════════════════════════════════════════════════╗
║  🧠 KNOWLEDGE ARCHAEOLOGY ENGINE  ▸ THINKING   focus: observer  ║
║  nodes: 247   edges: 891   anomalies: 34   cycle: 12            ║
╠═════════════════════════╦════════════════════════════════════════╣
║  💭 THINKING            ║  🔗 EMERGENT CONCEPTS                 ║
║                         ║                                        ║
║  The observer effect    ║  1. consciousness                      ║
║  implies that the act   ║  2. quantum_field                      ║
║  of measurement itself  ║  3. [ANOMALY] observer_effect          ║
║  collapses the wave     ║  4. vedic_akasha                       ║
║  function. But physics  ║  5. zero_point_field                   ║
║  refuses to define      ╠════════════════════════════════════════╣
║  what an "observer"     ║  📄 LIVE REPORT                       ║
║  actually is...         ║                                        ║
╠═════════════════════════╣  ## Cycle 12 — 14:32:07               ║
║  ⚡ OUTPUT              ║  Nodes: 247 | Edges: 891               ║
║                         ║                                        ║
║  CONNECTIONS: quantum   ║  Emergent concepts:                    ║
║  field | vedic_akasha   ║  - consciousness (weight: 18.4)        ║
║  | zero_point_field     ║  - observer_effect ⚠ (weight: 14.2)   ║
║  ANOMALY: mainstream    ║  - quantum_field (weight: 11.8)        ║
║  physics avoids...      ║                                        ║
║  NEXT: akashic field    ║                                        ║
╚═════════════════════════╩════════════════════════════════════════╝
  q / ctrl+c — quit gracefully  |  report saves automatically
```

**Panels:**
- **💭 THINKING** — R1's raw `<think>` reasoning, streamed live in blue
- **⚡ OUTPUT** — The agent's structured conclusions and connections
- **🔗 EMERGENT CONCEPTS** — Top-weighted nodes in the knowledge graph, updated each cycle
- **📄 LIVE REPORT** — The growing synthesis document, builds automatically

---

## Live Dashboard (kae-dash)

The TUI is the default view. For a browser view that survives closing the
terminal, or to watch a run from another machine, opt into the live telemetry
snapshot and start `kae-dash`.

```bash
# Terminal 1 — engine writes a snapshot at least once per second
go run . --seed "observer effect" --live-state .kae-dash/live.json

# Terminal 2 — read-only dashboard
go run ./cmd/kae-dash --live-state .kae-dash/live.json
# -> http://127.0.0.1:8099
```

`--live-state` (or `KAE_LIVE_STATE`) is opt-in and adds no work when unset.
The snapshot includes phase, focus, cycle, node/edge/anomaly/source counts,
top nodes, the streamed thinking and output tails, and the live report.

The dashboard also reads Qdrant and finished `report_*.md` files, so it can
reconstruct a run after it exits.

Security:

- Defaults to `127.0.0.1:8099`. Loopback access needs no token.
- Binding beyond loopback (`--addr 0.0.0.0:8099`) requires a token; the
  dashboard refuses to start without one.
- Set the token with `--token` or `KAE_DASH_TOKEN`. Append `?token=...` to the
  URL once; the dashboard stores it in an HttpOnly cookie.

```bash
KAE_DASH_TOKEN=... go run ./cmd/kae-dash --addr 0.0.0.0:8099
```

Dashboard failures never touch the engine: it is a separate process and the
telemetry write is best-effort.

## Discourse Streaming

Every cycle can be posted to a Discourse forum thread as it is written. The
first cycle creates the topic; later cycles are replies in the same thread, so
the thread grows with the run.

```bash
export DISCOURSE_URL="https://forum.example.com"
export DISCOURSE_API_KEY="..."
export DISCOURSE_API_USERNAME="system"      # optional, default system
export DISCOURSE_CATEGORY="12"              # optional, for a new topic

go run . --seed "observer effect"
```

Flags: `--discourse-url`, `--discourse-api-key`, `--discourse-username`,
`--discourse-category`, and `--discourse-topic <id>` to append to an existing
thread instead of creating one.

Streaming is asynchronous and best-effort; a forum that is slow or unreachable
cannot stall or fail the run. The report is still saved locally.

---

## KAE Lens

KAE Lens is an autonomous post-processing layer that fires when KAE deposits new knowledge into Qdrant. It reasons over the full topology of the ingested graph and surfaces connections, contradictions, clusters, and anomalies that KAE never explicitly made. For anomalies and contradictions, it runs a second focused LLM pass to produce a **data-grounded correction** from the actual source evidence.

```bash
cd kae-lens

# Start Qdrant (if not already running)
make qdrant-up

# Configure — Lens picks up your existing KAE .env keys automatically:
# OPENROUTER_API_KEY (required), OPENAI_API_KEY (optional, falls back to OpenRouter)

# Build and run
make build
make run-lens
# TUI in terminal + web dashboard at http://localhost:8080
```

### Finding Types

| Type | Correction pass | Meaning |
|---|---|---|
| `connection` | — | Unexpected cross-domain semantic link |
| `contradiction` | yes | Conflicting claims between knowledge nodes |
| `cluster` | — | Emergent concept group KAE never tagged |
| `anomaly` | yes | Outlier breaking mainstream consensus |

When a correction is produced it is stored on the finding and shown in the TUI trace panel (`enter` to expand).

Every finding also carries a **source URL map** (`point_id → URL`) built from the HTTP(S) source URLs of the chunks that were in scope. Source links appear in the TUI SOURCES block, as clickable links in the web dashboard, and URLs in HTML reports are auto-linkified.

### Adaptive Density

Lens adjusts its search width to local vector density so sparse regions get wide nets and dense regions get tight focused ones:

| Density | Nearby Points | Width | Threshold |
|---|---|---|---|
| very_sparse | 0 | 50 | 0.60 |
| sparse | 1–10 | 40 | 0.60 |
| medium | 11–50 | 20 | 0.65 |
| dense | 51–200 | 12 | 0.70 |
| very_dense | 200+ | 6 | 0.70 |

Lens findings are themselves embedded and stored in `kae_lens_findings` — a future pass can run Lens against its own findings, building third-order knowledge structures.

---

## KAE Analyzer

A standalone CLI for inspecting KAE runs stored in Qdrant.

```bash
cd kae-analyzer
go build -o kae-analyzer .

kae-analyzer runs                                    # List all runs
kae-analyzer analyze --run-id run_1775826869        # Analyze a specific run
kae-analyzer compare --runs run_123,run_456          # Compare runs for convergence
kae-analyzer anomalies --min-weight 4.0             # Find high-weight anomalies
kae-analyzer search --query "pseudo-psychology"      # Search concepts
kae-analyzer convergence --seed pseudopsychology     # Analyze convergence patterns
kae-analyzer stats                                   # Overall statistics
kae-analyzer export                                  # Export analysis to JSON

# Read-only data quality work
kae-analyzer audit --collections kae_chunks,kae_nodes,kae_meta_graph
kae-analyzer repair-plan --collection kae_chunks --dump-originals /tmp/rollback

# Retrieval check, then calibrate on one set and validate on another
kae-analyzer retrieval-check --queries queries.json --collection kae_chunks
kae-analyzer retrieval-calibrate \
  --calibration testdata/retrieval/calibration.json \
  --validation testdata/retrieval/validation.json
```

The analyzer loads the nearest `.env` by walking up from the working directory,
exactly like the engine, so retrieval checks work from the repository root or
from `kae-analyzer/` without exporting secrets first. Explicit environment
variables win over the file. Negative thresholds are model-specific and
provisional (`--negative-threshold` or `RETRIEVAL_NEGATIVE_THRESHOLD`
overrides); the report names the threshold's source and says whether it was
validated.

---

## KAE Forensics

A data quality tool for auditing and repairing Qdrant collections — catches points with missing payload fields or zero-magnitude vectors (never embedded) and fixes them in place.

```bash
cd kae-forensics
go build -o kae-forensics .

./kae-forensics           # dry-run: scan and report anomalies
./kae-forensics --repair  # re-embed and upsert corrected vectors
```

Checks performed:
- **Weak vector** — magnitude < 0.01 (un-embedded or corrupted); repaired by re-embedding the `document` payload via OpenAI `text-embedding-3-small`
- **Missing `source_material`** — payload field absent; flagged for review

Requires `OPENAI_API_KEY` when running with `--repair`. The collection name and gRPC address are configured at the top of `main.go`.

---

## KAE MCP Server

Exposes KAE and Qdrant to any MCP-compatible AI assistant (Claude, Cursor, etc.).

```bash
cd mcp
go build -o kae-mcp .
./kae-mcp
```

**Available tools:**

| Tool | Description |
|---|---|
| `qdrant_collections` | List all Qdrant collections with vector counts |
| `qdrant_list_runs` | List all KAE runs with node and anomaly counts |
| `qdrant_top_nodes` | Get highest-weight emergent concept nodes, optionally filtered by run |
| `qdrant_search_chunks` | Keyword search over ingested source passages |
| `qdrant_compare_runs` | Compare runs for independently converging concepts |
| `kae_start_run` | Start a new KAE run in headless mode, returns the report |
| `kae_meta_attractors` | Show attractor concepts from the persistent meta-graph (Tier 2) |
| `kae_domain_analysis` | Show domain bridges and moats from the meta-graph (Tier 2) |

---

## Project Structure

```
kae/
├── main.go                      # Entry point, CLI flags
├── go.mod                       # Dependencies
├── setup.sh                     # Start Qdrant (v1.19.1) + build binary
├── internal/
│   ├── config/
│   │   └── config.go            # Config loader (env vars + .env) — all provider keys
│   ├── llm/
│   │   ├── provider.go          # Provider interface (Stream, ModelName) + Chunk/Message types
│   │   ├── factory.go           # NewProvider("provider:model", keys) — routes to backend
│   │   ├── client.go            # OpenRouter streaming client (satisfies Provider)
│   │   ├── anthropic.go         # Native Anthropic API — SSE streaming, adaptive thinking
│   │   ├── openai.go            # Native OpenAI API
│   │   ├── gemini.go            # Google Gemini API — SSE, thought parts
│   │   ├── ollama.go            # Local Ollama — NDJSON streaming
│   │   └── compat.go            # Shared OpenAI-compatible SSE helper
│   ├── ensemble/
│   │   └── ensemble.go          # Fan-out to N providers; controversy scoring; dissenter detection
│   ├── runcontrol/
│   │   └── controller.go        # Novelty decay tracking; auto-stop; branch triggering
│   ├── anomaly/
│   │   ├── cluster.go           # Cosine-similarity clustering of Qdrant anomaly nodes
│   │   └── reporter.go          # Markdown report generator for meta-analysis
│   ├── graph/
│   │   └── graph.go             # Thread-safe knowledge graph (nodes, edges, anomalies)
│   ├── embeddings/
│   │   └── embedder.go          # APIEmbedder (OpenAI-compat) or HashEmbedder fallback
│   ├── store/
│   │   ├── qdrant.go            # Qdrant REST client — upsert, search, collections
│   │   └── scroll.go            # Scroll API — FetchAnomalyNodes for meta-analysis
│   ├── agent/
│   │   └── engine.go            # Core agent loop — ensemble, run controller, provider routing
│   ├── ingestion/
│   │   ├── wiki.go              # Wikipedia ingestion
│   │   ├── arxiv.go             # arxiv paper ingestion
│   │   └── gutenberg.go         # Project Gutenberg — gutendex API + formats map
│   └── ui/
│       └── app.go               # Bubbletea TUI — 4-panel layout
├── kae-lens/                    # Autonomous post-processing intelligence layer
│   ├── cmd/lens/main.go         # Lens binary entry point
│   ├── config/lens.yaml         # Configuration
│   ├── internal/
│   │   ├── lens/
│   │   │   ├── watcher.go       # Polls Qdrant for unprocessed KAE points
│   │   │   ├── density.go       # Adaptive search width by local vector density
│   │   │   ├── reasoner.go      # Core agent loop
│   │   │   ├── synthesizer.go   # LLM reasoning → findings JSON
│   │   │   ├── writer.go        # Embeds and upserts findings to kae_lens_findings
│   │   │   ├── tui/             # Bubbletea terminal dashboard
│   │   │   └── web/             # HTTP + SSE web dashboard (port 8080)
│   │   ├── llm/                 # OpenRouter + OpenAI client
│   │   └── qdrantclient/        # Qdrant gRPC client helpers
│   └── collections/             # Qdrant payload schemas
├── kae-analyzer/                # Post-run analysis CLI
│   └── main.go                  # runs, analyze, compare, anomalies, search, convergence, export
├── kae-forensics/               # Data quality auditor and repair tool
│   └── main.go                  # Scans for weak vectors / missing fields; --repair re-embeds in place
└── mcp/                         # MCP server for AI assistant integration
    └── main.go                  # JSON-RPC over stdio — 8 tools
```

---

## How The Agent Loop Works

```
Phase 0  SEED           Agent chooses its own entry concept (or uses --seed)
Phase 1  INGEST         Pulls sources on current topic (Wikipedia, arXiv, Gutenberg,
                        Semantic Scholar, OpenAlex, CORE*, PubMed)  *requires CORE_API_KEY
Phase 2  EMBED          Embeds chunks and stores them in Qdrant
Phase 3  SEARCH         Retrieves semantically similar passages from vector memory
Phase 4  THINK          Single model reasons visibly — you watch it think
         OR
Phase 4  ENSEMBLE       N models reason in parallel; controversy score computed
Phase 5  CONNECT        Extracts connections, adds nodes/edges to knowledge graph
Phase 6  SCORE          Contradiction scoring per topic
Phase 7  ANOMALY        Scans for where consensus goes silent or contradicts itself
         └──────────────► If anomaly score ≥ threshold: background CITATION CRAWL
                          (Semantic Scholar suppressed lineages + citation chain BFS)
                          Results queued and picked up by next cycle's INGEST phase
Phase 8  REPORT         Updates the live markdown + HTML report
         └──────────────► Novelty check → LOOP or STOP
```

Runs until:
- Graph novelty drops below `--novelty-threshold` for `--stagnation-window` cycles → saves report and stops (or restarts if `--auto-restart` is set)
- `--cycles` limit reached
- You hit `q` or `ctrl+c` (graceful save)

---

## Models

KAE uses two model roles, each configurable with `provider:model` syntax:

| Role | Default | Purpose |
|---|---|---|
| **Brain** (`--model`) | `deepseek/deepseek-v4-pro` | Deep reasoning, visible `<think>` blocks, connection-making |
| **Fast** (`--fast`) | `google/gemini-2.5-flash` | Bulk passes, seed selection |

Examples:

```bash
# OpenRouter (default — bare name works)
--model "deepseek/deepseek-v4-pro"

# Anthropic native API with adaptive thinking
--model "anthropic:claude-opus-4-6"

# Local Ollama
--model "ollama:llama3.1"
```

In **ensemble mode** (`--ensemble`), the brain role is replaced by N providers running in parallel. Each provider independently reasons over the same context; a controversy score is computed from concept-overlap disagreement (Jaccard). Topics with controversy > `--branch-threshold` are flagged as anomalies and can auto-trigger focus branches.

---

## Vector Memory (Qdrant)

KAE uses Qdrant as persistent vector memory. Ingested source chunks are embedded and stored, and each cycle retrieves the most similar passages from the current run (or from all runs with `--shared`) to ground the reasoning. Concept nodes are also stored for cross-run convergence.

The current space is **`google/gemini-embedding-2`, 3072 dimensions, Cosine**.
KAE's collections were reset onto it on 2026-12-03; older 1536-dim vectors are
archived at `~/.kae-backups/2026-12-03-pre-gemini/` and are not searchable by the
new space.

## Ingestion Sources

| Source | Key required | Strength |
|---|---|---|
| Wikipedia | none | Broad concept grounding |
| arXiv | none | Cutting-edge preprints (physics, AI, math) |
| Project Gutenberg | none | Ancient philosophy and primary texts |
| Semantic Scholar | none | Academic index with one-sentence tl;dr summaries |
| OpenAlex | none | Massive open index — tags works with broad scientific concepts |
| CORE | `CORE_API_KEY` | World's largest open-access aggregator — full abstract density |
| PubMed | none | Biomedical and neuroscience abstracts |

All sources run in parallel each cycle. CORE is silently skipped if the key is absent.

---

## Vector Memory (Qdrant)

| Setting | Detail |
|---------|--------|
| Version | `qdrant/qdrant:v1.19.1` (pinned) |
| Collections | `kae_chunks` (text chunks), `kae_nodes` (graph), `kae_meta_graph` (cross-run meta-graph), `kae_lens_findings` (Lens findings) |
| Distance | Cosine |
| Payload indexes | `domain`, `label` (keyword, created before HNSW builds) |
| `kae_chunks` payload | `text`, `source`, `run_topic`, `semantic_domain`, `domain_confidence`, `run_id`, `chunk_id`, `point_id`, `source_id`, `source_native_id`, `source_version`, `coverage`, `content_kind`, `rights`, `locator`, `chunk_index`, `chunk_count`, `content_hash`, `evidence_id`, `extractor`, `chunker`, `embedding_model`, `embedding_dims`, `embedding_space` |
| Batch size | 20 chunks per embed/upsert request |
| Retry | 3 attempts with exponential backoff for embed and upsert calls |
| Write verification | Each batch is read back after upsert; only verified chunks become provenance |
| `hnsw_ef` | `max(k×4, 64)` at query time |
| Embedding | Required OpenAI-compatible endpoint; default `google/gemini-embedding-2` (3072-dim). Responses are validated for count, index order, dimensions, finiteness and non-zero magnitude; mismatched spaces are refused. |
| Memory isolation | Each run searches only its own chunks by default — use `--shared` to search across all runs |
| Network access | Binds to `0.0.0.0:6333` — accessible on LAN by default |
| Persisted path | `/qdrant/storage` only (named volume `kae-qdrant-data`) |

Qdrant is optional in the sense that the engine still runs without it, but
retrieval and persistence are unavailable and those failures are reported
(collection verification fails at startup, and writes are not silently
discarded). There is no in-memory vector fallback.

### Upgrading Qdrant

Storage compatibility is guaranteed for **one minor version only**, and Qdrant cannot be
downgraded. To cross more than one minor, step through them one at a time.

Back up the volume before recreating the container. Qdrant's mmap files are sparse
(24.6 GB of real blocks vs 39.1 GB apparent), so use GNU `tar -cS`; BusyBox `tar` writes the
holes out in full. `--log-driver none` matters — without it Docker's json-file driver
duplicates the whole stream into `/var/lib/docker` and can fill the host disk:

```bash
docker run --rm --log-driver none \
  -v kae-qdrant-data:/src:ro -v /path/to/backups:/dst \
  debian:stable-slim tar -cSf /dst/kae-qdrant-data.tar -C /src .
```

> **Snapshots are not persisted.** Qdrant writes them to `/qdrant/snapshots`, which is *not*
> volume-mounted, so they live in the container's writable layer and are destroyed by any
> `docker rm` — including every version upgrade. Copy anything you need off first, or mount a
> volume at `/qdrant/snapshots`.

---

## Roadmap

### Tier 0 — Foundation (complete)
- [x] Core agent loop
- [x] OpenRouter streaming with R1 think-block parser
- [x] Thread-safe knowledge graph
- [x] Bubbletea TUI
- [x] Wikipedia, arxiv, Project Gutenberg ingestion
- [x] Qdrant vector memory with run isolation
- [x] Graph persistence (save/load JSON snapshots)
- [x] Markdown + HTML report export

### Tier 1 — Core Engine Enhancements (complete)
- [x] **Multi-provider support** — Anthropic, OpenAI, Gemini, Ollama, OpenRouter via unified `provider:model` syntax
- [x] **Multi-model ensemble reasoning** — parallel fan-out, controversy scoring, dissenter detection
- [x] **Novelty decay detection** — auto-stop when graph stagnates; configurable threshold + window
- [x] **Auto-restart** (`--auto-restart`) — saves report and starts a fresh run on stagnation
- [x] **Auto-branching** — high ensemble controversy triggers focus branch
- [x] **Anomaly clustering** — cosine-similarity grouping of anomaly nodes across runs
- [x] **Cross-run meta-analysis** (`--analyze`) — finds "convergent heresies" (anomalies that appear independently across multiple runs)
- [x] **Headless mode** (`--headless`) — run without TUI for scripting and MCP integration
- [x] **Expanded ingestion** — Semantic Scholar, OpenAlex, CORE, PubMed alongside Wikipedia, arXiv, Gutenberg
- [x] **KAE Analyzer** — standalone CLI for post-run inspection (runs, anomalies, convergence, search, export)
- [x] **KAE MCP Server** — exposes KAE + Qdrant to any MCP-compatible AI assistant
- [x] **KAE Lens** — autonomous post-processing layer; adaptive density reasoning; TUI + web dashboard
- [x] **Lens anomaly correction** — data-grounded second LLM pass resolves anomaly/contradiction findings against source evidence
- [x] **Lens performance tuning** — per-call LLM timeout, relaxed density thresholds, paced batch polling
- [x] **Source paper links** — findings carry a `source_urls` map; TUI, web dashboard, and HTML reports all surface clickable links to the originating papers
- [x] **Domain contamination fix** — `kae_chunks` now stores `run_topic` (what the run was exploring) separately from `semantic_domain` (what the chunk is actually about); each embed batch is LLM-classified via `ClassifyDomainBatch`; migrate existing chunks with `go run ./scripts/migrate_domains [--dry-run]`

### Tier 2 — Knowledge Graph Intelligence (complete)
- [x] **Persistent meta-graph** (`kae_meta_graph`) — cross-run concept aggregation with attractor detection; update runs synchronously after each run and reports merged/new concept counts
- [x] **Citation chain excavation** — BFS over Semantic Scholar citation graph; suppressed lineage detection; wired into score phase — automatically fires on high-anomaly concepts and queues results for the next ingest cycle
- [x] **Domain boundary detection** — bridge concepts (cross-domain connectors) and moats (isolated domain pairs)

### Tier 3+ — Coming Next
- [ ] Active learning / adaptive ingestion
- [ ] Self-improvement feedback loop
- [ ] Lens Pass 2 — reason over findings to build third-order knowledge structures
- [ ] Extended visualization

---

## The Hypothesis

> If you ingest enough human knowledge with no agenda,  
> follow contradictions instead of avoiding them,  
> and let an unbiased reasoner connect the dots —  
>  
> The emergent model looks nothing like the textbook.  
> But it looks exactly like what the outliers figured out  
> working alone, across centuries, in every culture.  
>  
> That's the report we're building.

---

*KAE v1.1 — Built in WSL2 | Go | OpenRouter · Anthropic · OpenAI · Gemini · Ollama | Qdrant v1.19.1 | Pure curiosity*

---

## Lens Corrections and Provenance (issue #7)

KAE can generate *lens corrections* — analytical passages written by a model
about ingested material rather than lifted from it. They are useful, and they
are a different kind of thing from a source passage. Two properties keep that
distinction intact through storage and retrieval:

- **`lens_correction: true`** on the stored chunk, so a correction is never
  returned looking like primary source text.
- **The run topic is written under its own payload key**, never under
  `"topic"`. The neighbour decoder falls back
  `domain → semantic_domain → topic`, so a correction that leaked its run
  topic into `"topic"` would be read back with `Domain` equal to the run
  topic — reintroducing the cross-domain contamination that `7d1b9f9` removed,
  but inside generated artefacts where it is harder to notice.

Both are covered by tests that bind to the writer's own key constant rather
than a hardcoded string, so reverting the fix makes them fail:

```
internal/store/lens_correction_test.go          TestStoreChunkPreservesLensCorrection
                                                TestSearchChunksReadsLensCorrection
kae-lens/internal/lens/domain_contamination_test.go
                                                TestLensCorrectionDoesNotContaminateDomain
                                                TestLensCorrectionKeepsRunTopicSeparate
```

Design rule this encodes: **a generated artefact must carry the same
provenance discipline as a stored one.** Retrieval that cannot distinguish
"a model said this" from "the source said this" is not retrieval, it is
conflation.

See `CONTAMINATION_FIX_PLAN.md` for the original contamination analysis;
this section covers the case that analysis did not anticipate — contamination
returning through the writer rather than the ingest path.

---

## Ingestion Writes and Embedding Space (issues #11 and #13)

An ingestion that reports success must have actually stored the passages it
claims, in the embedding space the collection expects. Two defects were closed:

- **Silent partial ingestion.** The embed phase continued after embed errors,
  discarded every `StoreChunk` error, and aggregated node provenance from
  chunks that might never have persisted.
- **Unchecked embedding space.** An existing collection was accepted on HTTP
  200 without checking its vector size or distance, and search would happily
  compare vectors from different models.

What the engine does now:

- **Embedding responses are validated** before use: one vector per input,
  per-item `index` treated as authoritative (out-of-order responses are
  reordered, duplicates and gaps are rejected), expected dimensions, finite
  components, non-zero magnitude. Network, 429, 5xx and truncated responses are
  retried with bounded backoff; 4xx is not.
- **Writes are acknowledged and verified.** Chunks are upserted in batches of
  20 with `wait=true`, and each batch is read back from Qdrant. Only verified
  chunks become provenance for the topic node. The phase reports
  `expected / embedded / written / verified / failed` with a
  `complete | partial | failed` status.
- **Retries are idempotent.** Chunk IDs are deterministic per
  run/topic/index, so a retry replaces the same points and cannot duplicate or
  drop previously stored evidence. Verified IDs are checkpointed under
  `KAE_CHECKPOINT_DIR` (default `.kae-checkpoints/`) and resumed on the next
  attempt.
- **Incompatible spaces are refused.** Startup compares the collection's vector
  size and distance with KAE's (`3072`, Cosine) and errors instead of writing;
  `StoreChunks`, `SearchChunks` and `FindSimilarNodes` reject vectors of the
  wrong size. `EMBEDDINGS_URL`, `EMBEDDINGS_KEY`, `EMBEDDINGS_MODEL` and
  `EMBEDDINGS_DIM` are the configuration surface — there is no local hashing
  fallback.
- **New vectors carry their manifest.** Each new chunk records
  `embedding_model`, `embedding_dims` and `embedding_space`
  (`model:dimensions:distance:version`). Nodes record the same manifest, and the
  meta-graph copies it from the node vector it stores; meta-nodes also record
  `origin: derived` and the `evidence_ids` they aggregate. Lens correction
  chunks carry the manifest plus stable source/content/evidence identity. Older
  points have no producer model, which the audit reports as `unrecorded` rather
  than guessing, and a merge never fills a blank manifest on an unchanged
  vector.

Covered by failure-injection tests:

```
internal/embeddings/embedder_validation_test.go
    short / reordered / duplicate-index responses, wrong dimension,
    zero and non-finite vectors, 5xx retry, 4xx no-retry
internal/embeddings/manifest_test.go
    manifest identity and compatibility
internal/store/write_hardening_test.go
    wait acknowledgement, mid-batch 5xx retry, bounded attempts, readback
internal/store/collection_config_test.go
    matching collection, wrong size, wrong distance, named vectors, creation
internal/store/embedding_manifest_test.go
    manifest persisted, absent when unknown, read back
internal/agent/embed_test.go
    full verification, partial batch failure, unreadable readback,
    embedding-space refusal, checkpoint resume
kae-analyzer/audit_test.go
    read-only guarantee, payload coverage, duplicate split, unknown keys,
    producer recording, dimension mismatch
```

**Read-only inventory.** `kae-analyzer audit` inventories collections without
writing: exact counts, sampled payload coverage, missing fields, repeated
passages keyed by stable `evidence_id` and split into same-run and cross-run,
recorded producers,
unknown payload keys, and vector size/distance against the expected space. The
first run (before the 2026-12-03 reset to Gemini embeddings) is committed at
`Reports/qdrant_inventory_2026-12-03.md`. It found KAE's collections at
1536/Cosine as expected, 107 repeated chunk pairs in
`kae_chunks` (47 same-run, 60 cross-run), no recorded producer on old KAE
points, and Meta-Bridge and FIELDWORK in a separate 3072-dim space
(FIELDWORK records `google/gemini-embedding-2`).

**Repair planning and retrieval checks.** `kae-analyzer repair-plan` selects
only points whose recorded space differs from the target (or whose vector is
missing/zero), reports exact affected counts and a cost estimate when a price is
given, refuses in-place repair when the collection dimension differs, and can
export the affected points with a SHA-256 as rollback material. It never writes.
`kae-analyzer retrieval-check` runs independent queries with positives,
negatives and counterexamples, excludes self-matches, and states its confidence
limits. Failed queries stay in the denominators and are reported as execution
failures; an empty or self-match-only negative is no evidence, not a pass.
`kae-analyzer retrieval-calibrate` tunes a threshold on one set and evaluates it
on another, refusing identical files.

**Executed on 2026-12-03** across five seeded cycles (85 chunks from 33
sources, 25 nodes, 25 meta concepts), all 3072-dim with
`google/gemini-embedding-2` recorded on every chunk written after the manifest
landed. `repair-plan` selected 0 points. The later v1.2.0 check, run with no
exported environment on the 109-chunk corpus, hit 4/4 independent positives at
rank 1 (MRR 1.00) and passed 3/3 obvious negatives at 0.70; weakest positive
0.785, strongest negative 0.565, margin +0.220.

The calibration run shows why 0.70 is not a universal constant. On a set that
includes near misses it chose 0.754; on the independent validation set it kept
4/4 positives (MRR 0.65) and passed 5/5 negatives, but the weakest positive
(0.734) still scored below the strongest negative (0.753). The classes overlap:
a threshold screens obvious counterexamples but does not establish relevance for
semantically related, unsupported questions.

Reports: `Reports/qdrant_inventory_populated_2026-12-03.md`,
`Reports/retrieval_check_2026-12-03_after.md`,
`Reports/retrieval_calibration_2026-12-03.md`,
`Reports/provenance_and_manifest_audit_2026-12-03.md`, queries in
`Reports/retrieval_queries_2026-12-03.json`. Applying a repair remains subject
to measured need and approval; none was needed here.

**Scope note.** The Go tests use `httptest` fakes: they assert request shape and
client behaviour, not a round trip against a live Qdrant. The audit is the
opposite trade-off — it reads the live deployment but draws no retrieval-quality
conclusion from it.

---

## Source Identity and Provenance (issue #12)

A chunk point ID is a **run occurrence**: `run/topic/index`, different every
time the same source is ingested. Identity is recorded separately so the same
passage can be recognised across runs without deleting run history.

| Field | Meaning |
|---|---|
| `source_id` | Canonical document identity: SHA-256 of a normalised URL (scheme/host case, fragment and `utm_*` removed) or a normalised title when no URL exists |
| `source_native_id` | Publisher ID when known: arXiv ID, PMID, DOI, Gutenberg ID |
| `source_version` | Revision when the source exposes one (arXiv `vN`); empty means unknown |
| `content_hash` | SHA-256 of the chunk text with whitespace collapsed |
| `evidence_id` | Stable passage identity: `source_id + content_hash + chunk_index` |
| `chunk_id` / `point_id` | This run's occurrence and the Qdrant point ID it maps to |
| `locator` | `chunk i/n` — the only locator actually known; no page numbers are invented |
| `chunk_index` / `chunk_count` | Position and the chunker's expected count for the source |
| `coverage` | `abstract_only`, `full_text`, `partial`, or `unknown` |
| `content_kind` | `primary_text`, `abstract`, `generated_summary`, or `unknown` |
| `rights` | Licence when known (`public-domain`, `open-access`, `CC-BY-SA-4.0`); empty means unknown |
| `extractor` / `chunker` | Revision strings, so a changed pipeline is traceable |

Duplicates are **measured, not erased**. Repeating the same seed produced 18
cross-run duplicate passages with identical `evidence_id`s in the audit; both
occurrences remain stored and counted. The audit also reconciles each source
occurrence's stored point count against `chunk_count` (0 mismatches on 33
sources).

Graph output distinguishes evidence from interpretation:

- Ingested topic nodes: `origin: primary`, `evidence_ids` = the verified point
  IDs the node is built from.
- Inferred connections and anomaly/controversy nodes: `origin: derived`, citing
  the retrieved points the interpretation used.
- Edges inherit the union of their endpoints' `evidence_ids`.
- Meta-graph nodes: `origin: derived`, `evidence_ids` = the union of the nodes
  they aggregate, and the embedding-space manifest of the stored vector. A merge
  adds evidence but never fills a blank manifest on an unchanged vector.
- Lens findings carry `origin: derived` and their `source_point_ids`; correction
  chunks carry their own `source_id`, `content_hash`, `evidence_id`, locator,
  `content_kind: generated_summary` and embedding manifest.

Compatibility: points written before these fields existed are reported as
`without evidence_id` / `without source_id` (34 in the current collection) and
are **not rewritten**. The same applies to 15 nodes and 27 meta-graph points
without a recorded producer. The omissions are historical, not guessed at; no
page, producer or version is invented for them.

---

## Development

```bash
make fmt      # format every Go module in place
make test     # run tests in every module
make ci       # what CI runs: fmt-check + vet + build + test
make hooks    # install the pre-commit gofmt hook (once per clone)
```

CI fails on `gofmt -l`, which is checked per module (`.`, `kae-lens`,
`mcp`, `kae-analyzer`). Run `make hooks` once after cloning and the check
runs before every commit instead of after every push.

Analyzer regression tests live beside the code: `config_test.go` (`.env`
walk-up and precedence), `retrieval_accounting_test.go` (failure denominators,
empty and self-match results), `retrieval_threshold_test.go` (model precedence,
deterministic calibration, independent sets) and `retrieval_space_test.go`
(incompatible collection refused). Provenance tests are
`internal/metagraph/metagraph_test.go` and
`kae-lens/internal/lens/correction_provenance_test.go`.

### Versioning

Each binary has a `main.version` set at build time with
`-X main.version=<tag>`. Local builds report `dev`; release builds report the
git tag. All four binaries accept `--version` (`kae-analyzer` provides it via
cobra):

```bash
kae --version
lens --version
kae_mcp --version
kae-analyzer --version
```

Current release: **v1.2.0** (2026-12-03).


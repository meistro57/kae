# KAE — Claude Code Guide

## Repo structure

Four independent Go modules in one repo:

| Path | Module | Binary | Purpose |
|------|--------|--------|---------|
| `/` | `github.com/meistro57/kae` | `./kae` | KAE ingestion engine (chunking, embedding, Qdrant write) |
| `kae-lens/` | `github.com/meistro/kae` | `./kae-lens/lens` | Lens synthesis agent (reasoning, findings, corrections) |
| `mcp/` | standalone | `./mcp/kae_mcp` | MCP server exposing KAE/Qdrant tools to Claude |
| `kae-analyzer/` | standalone | `./kae-analyzer/kae-analyzer` | CLI for post-run inspection |
| `kae-forensics/` | standalone | `./kae-forensics/kae-forensics` | Data quality auditor — scans for weak vectors, repairs via re-embed |

## Build

```bash
# From kae-lens/ — builds all four binaries (kae, lens, kae_mcp, kae-analyzer)
make build

# Individual
go build -o kae .                          # root
cd kae-lens && go build -o lens ./cmd/lens # lens
```

All four binaries have `main.version` (`dev` locally, the git tag in release
builds via `-X main.version=...`) and accept `--version`. Current release is
v1.2.0.

## Run

```bash
# Lens — daemon with TUI (logs → lens.log)
cd kae-lens && ./lens

# Lens — daemon, plain stdout logs
./lens --no-tui

# Lens — drain queue once then exit
./lens --once

# Lens — clear all processed flags and reprocess everything
./lens --reprocess
```

Config lives at `kae-lens/config/lens.yaml`.

## Qdrant

- **HTTP (REST/MCP)**: `localhost:6333`
- **gRPC (Go client)**: `localhost:6334`
- Docker: `make qdrant-up` / `make qdrant-down` from `kae-lens/`

### Collections

Vector space: `google/gemini-embedding-2`, 3072 dims, Cosine (`store.VectorDim`,
override with `EMBEDDINGS_DIM`). Collections were reset onto this space on
2026-12-03; a collection with another size is refused.

| Collection | ID type | Purpose |
|---|---|---|
| `kae_chunks` | uint64 numeric | Knowledge base — KAE writes, Lens reads. Payload: `text`, `source`, `run_topic`, `semantic_domain`, `domain_confidence`, `run_id`, `embedding_model`, `embedding_dims`, `embedding_space` |
| `kae_nodes` | uint64 numeric | Per-run concept nodes with weights and anomaly flags |
| `kae_meta_graph` | uint64 numeric | Persistent cross-run concept graph (Tier 2) |
| `kae_lens_findings` | UUID | Lens output findings |

### MCP servers

Two MCP servers are configured in `~/.claude.json`:
- **`qdrant`** — generic Qdrant find/store (via `mcp-server-qdrant` uvx package)
- **`kae`** — custom KAE tools: `qdrant_collections`, `qdrant_list_runs`, `qdrant_top_nodes`, `qdrant_search_chunks`, `qdrant_compare_runs`, `kae_start_run`, `kae_meta_attractors`, `kae_domain_analysis`

Restart Claude Code after changing MCP config.

## KAE CLI (Tier 2 flags)

```bash
# After a run, view attractor concepts (appeared in 3+ independent runs)
./kae --attractors --attractor-min-runs 3

# Domain bridge/moat analysis from meta-graph
./kae --domain-analysis

# Skip meta-graph update for this run
./kae --no-meta-graph --seed "test topic"
```

The meta-graph (`kae_meta_graph`) is updated automatically after every run unless `--no-meta-graph` is set.

Read-only collection inventory (counts, vector space, payload coverage,
duplicates, recorded producer models — no writes):

```bash
cd kae-analyzer && go run . audit
cd kae-analyzer && go run . audit --all --sample 2000 --out inventory.md

# Read-only repair plan; no writes, cost only with --price-per-mtok
cd kae-analyzer && go run . repair-plan --collection kae_chunks --dump-originals /tmp/rollback

# Retrieval check with independent positives and negatives (needs data)
cd kae-analyzer && go run . retrieval-check --collection kae_chunks --queries queries.json

# Tune on one set, evaluate on another; refuses identical files
cd kae-analyzer && go run . retrieval-calibrate \
  --calibration testdata/retrieval/calibration.json \
  --validation testdata/retrieval/validation.json
```

The analyzer loads the nearest `.env` by walking up from the working directory,
matching the engine. Explicit environment variables win and loaded values are
never printed. Negative thresholds are model-specific and provisional
(`RETRIEVAL_NEGATIVE_THRESHOLD` overrides); the shipped 0.70 for Gemini
Embedding 2 came from a small calibration set and is not a universal constant.

## Key invariants

**Always use `qdrantclient.PointIDStr(id)` — never `id.GetUuid()` — when extracting IDs from Qdrant points.**  
`kae_chunks` uses uint64 numeric IDs; `GetUuid()` returns `""` for them, which breaks source citation in synthesis and correction prompts.

**Correction chunks** written back to `kae_chunks` carry `lens_correction: true` and `lens_processed: true`. They are permanently excluded from re-processing — `ClearProcessedFlags` skips them. They also carry stable `source_id`/`content_hash`/`evidence_id` identity and the embedding-space manifest, like engine-written chunks; do not add a correction path that omits them.

**Chunk identity has two layers.** `chunk_id`/`point_id` are run occurrences; `source_id`, `content_hash` and `evidence_id` are stable across runs (`internal/ingestion/identity.go`). Never deduplicate by deleting run history: the audit measures repeats by `evidence_id` instead.

**Graph output distinguishes evidence from interpretation.** Ingested nodes are `origin=primary` with `evidence_ids`; inferred/anomaly nodes are `derived` and cite the retrieved points; edges inherit their endpoints' evidence. Lens findings are `derived`. Meta-graph nodes are `derived`, record the evidence IDs of the nodes they aggregate, and record the embedding-space manifest of the vector they store. A merge never fills a blank manifest on an existing vector: that vector was not rewritten, so its producer would be invented.

**Runs stop on `PhaseStable`, never on a cycle counter.** `Snapshot.Cycles`
increments at the start of a cycle, so treating `cycles >= max` as completion kills
the final cycle before ingestion writes anything. `main.go` centralises this in
`runComplete`.

**Optimistic mark-processed**: Lens marks points `lens_processed=true` *before* reasoning starts to prevent duplicate batches. Double-processing is harmless; missed processing is not.

**Ingestion writes are verified, not assumed**: the embed phase upserts with `wait=true`, reads each batch back from Qdrant, and counts expected/written/verified separately. Topic-node provenance comes only from verified chunks. Per-run progress is checkpointed under `KAE_CHECKPOINT_DIR` (default `.kae-checkpoints/`), and chunk IDs are deterministic per run/topic/index so retries replace rather than duplicate. Embedding responses are rejected if the count, indices, dimensions, finiteness or magnitude are wrong, and the engine refuses to write when its embedding dimensions differ from the collection's. New chunks record `embedding_model`/`embedding_dims`/`embedding_space`; old points have no producer model and `kae-analyzer audit` reports that as unknown.

## Tests

```bash
go test ./...                               # KAE engine
cd kae-lens && go test ./internal/lens/... -v
```

## Lens pipeline (brief)

```
Watcher (polls kae_chunks) 
  → Reasoner.ProcessBatch
    → DensityCalculator.Assess   (adaptive search width + threshold)
    → QueryNeighbors             (Qdrant vector search)
    → Synthesizer.Synthesize     (LLM → findings JSON)
    → Synthesizer.Correct        (anomaly/contradiction only → correction text)
    → Writer.Write               (→ kae_lens_findings)
    → Writer.WriteCorrectionChunks (→ kae_chunks with lens_correction=true)
```

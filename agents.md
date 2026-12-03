# KAE Agents

Knowledge Archaeology Engine — agent architecture reference.

---

## Overview

KAE runs a single engine agent in a continuous cycle. It uses two LLM clients (a deep-thinking model and a fast bulk model), an in-memory graph, and an optional Qdrant vector store for semantic memory across cycles.

```
seed → [ ingest → think → connect → anomaly scan → report ] × N cycles
```

---

## Models

| Role | Default | Flag | Purpose |
|------|---------|------|---------|
| **brain** | `deepseek/deepseek-v4-pro` | `-model` | Deep reasoning, connection finding, anomaly detection |
| **fast** | `google/gemini-2.5-flash` | `-fast` | Bulk ingestion summaries and supplementation |

Both route through OpenRouter (`OPENROUTER_API_KEY`).

---

## Phases

Each cycle runs these phases in order:

### 1. SEEDING
Runs once at startup. If no `-seed` flag is given, the brain model is asked to choose a foundational concept that maximally reconciles contradictions in human knowledge. Falls back to `"consciousness"` on empty response.

### 2. INGESTING
Seven external sources are queried for the current topic:

| Source | Implementation | What it provides |
|--------|---------------|-----------------|
| **Wikipedia** | `ingestion.WikiSummary` | Plain-text intro extract; real URL stored as source |
| **arxiv** | `ingestion.ArxivSearchMulti` | Papers per configured category (default 1 each); abstracts + URLs stored |
| **Project Gutenberg** | `ingestion.GutenbergFetch` / `FetchBookText` | Up to 2 classical/ancient texts via Gutendex; metadata + excerpt stored |
| **Semantic Scholar** | `ingestion.SemanticScholarSearch` | Up to 5 papers with `tl;dr` summaries |
| **OpenAlex** | `ingestion.OpenAlexSearch` | Up to 5 scholarly works with concept tagging |
| **CORE** | `ingestion.CoreSearch` | Up to 5 open-access full texts (silently skipped without `CORE_API_KEY`) |
| **PubMed** | `ingestion.PubMedSearch` | Up to 5 biomedical/neuroscience abstracts |

Chunks left by earlier citation crawls are drained from an in-process queue
first. All sources then run in parallel; any source that fails emits its error
and is skipped — the engine never aborts on a missing source.

The combined content is returned and passed into the THINKING phase. Ingested chunks are embedded and written to Qdrant in verified batches; the topic's verified source URLs are stored on the graph node (`domain=ingested`, `weight=1.0`).

**HTTP:** All ingestion sources share a single `*http.Client` with a 15-second timeout (`internal/ingestion/client.go`). No source can stall the engine.

### 3. THINKING
The brain model receives:
- Current topic and graph summary
- Up to 8 semantically related source passages retrieved from `kae_chunks` (current run only unless `--shared`)

`<think>` blocks are streamed live to the UI thinking panel. The model is prompted to return a structured response:

```
CONNECTIONS: <concept1> | <concept2> | <concept3>
ANOMALY: <where consensus fails, or "none">
ANOMALY_SCORE: <0-10>
NEXT: <next concept to research>
```

### 4. CONNECTING
The structured response is parsed and applied to the graph:
- Each connection becomes an `inferred` node (weight 0.5)
- Edges are created (`connects_to`, confidence 0.7) — both endpoint node weights increase by the confidence value
- Anomaly nodes are created only when R1 rates the anomaly ≥ 7/10 (`[ANOMALY] {description}`, weight scaled from score, `anomaly=true`)
- All new nodes are embedded and stored in Qdrant after the cycle; failures are reported, not discarded

### 5. ANOMALY SCAN
Queries the graph for all nodes flagged `anomaly=true` and emits the count to the UI.

### 6. REPORT
Generates a markdown summary for the cycle: timestamp, graph stats, and the top 5 nodes by weight (anomaly nodes marked with ⚠). Appended to the live report panel and the in-memory report string.

---

## Graph

In-memory, thread-safe. No persistence between runs (Qdrant provides cross-run vector memory).

**Nodes** — `{ID, Label, Domain, Sources[], Weight, Anomaly}`

**Edges** — `{From, To, Relation, Confidence}`

**Weight accumulation:**
- Node created: initial weight from domain (`ingested=1.0`, `inferred=0.5`, anomaly weight scaled from score)
- Node re-encountered: weight accumulates additively
- Edge added: both endpoint nodes gain `+confidence`

**Domains:**
- `ingested` — directly researched topic (real source URLs in `Sources[]`)
- `inferred` — connection identified by R1
- `anomaly` — consensus gap flagged by R1 (score ≥ 7/10)

---

## Ingestion Package (`internal/ingestion/`)

| File | Purpose |
|------|---------|
| `client.go` | Shared `*http.Client` with 15s timeout |
| `wiki.go` | `WikiSummary(topic)` → Wikipedia API, returns extract + URL |
| `arxiv.go` | `ArxivSearch(topic, n)` → arxiv Atom API, returns `[]ArxivResult`; `ArxivDigest()` formats for prompts |
| `gutenberg.go` | `GutenbergSearch(topic, n)` → Gutendex JSON API, returns `[]GutenbergResult`; `GutenbergDigest(withExcerpts)` fetches text excerpts and formats for prompts |

---

## Vector Store (Qdrant)

Qdrant provides vector memory. Collections are created on startup and their
configuration is verified: an existing collection whose vector size or distance
does not match KAE's is refused rather than silently reused (issue #13). The
engine still runs if Qdrant is unreachable, but storage errors are now emitted
instead of discarded (issue #11).

| Detail | Value |
|--------|-------|
| Collections | `kae_chunks` (source passages), `kae_nodes` (graph nodes), `kae_meta_graph` (cross-run concepts) |
| Dimensions | 3072 (`store.VectorDim`, override with `EMBEDDINGS_DIM`) |
| Distance | Cosine (verified on startup) |
| Default URL | `http://localhost:6333` (override: `QDRANT_URL`) |

**Embedding method:** an OpenAI-compatible embeddings endpoint, default
OpenRouter `google/gemini-embedding-2` (`EMBEDDINGS_URL`,
`EMBEDDINGS_KEY`, `EMBEDDINGS_MODEL`). There is no local feature-hashing
fallback. Responses are validated for count, per-item index, dimensions,
finite/non-zero components, and transient failures are retried with bounded
backoff.

**Write path per cycle:**
- Ingested chunks are embedded in batches of 20, upserted with `wait=true`, and
  read back from Qdrant before they count as evidence. A batch that cannot be
  verified is reported as partial or failed rather than silently dropped.
- Topic and graph nodes are embedded and stored after the chunk phase; store
  errors are emitted with counts instead of discarded.
- Progress is checkpointed per run/topic in `KAE_CHECKPOINT_DIR`
  (default `.kae-checkpoints/`), so a retry skips batches already verified.
- New chunks record `embedding_model`, `embedding_dims` and `embedding_space`;
  nodes record the same manifest. Older points have no producer model and the
  read-only audit (`kae-analyzer audit`) reports them as `unrecorded` instead of
  guessing.
- Chunks also carry stable provenance: `source_id`, `source_native_id`,
  `source_version`, `content_hash`, `evidence_id`, a `chunk i/n` locator,
  coverage/content-kind/rights, and extractor/chunker revisions. Point IDs stay
  run-scoped, so the same passage across runs is measurable rather than merged.
- Nodes record `origin` (`primary` or `derived`) and the `evidence_ids` they
  cite; edges inherit their endpoints' evidence. Lens findings are marked
  `origin: derived`.
- Meta-graph nodes are `origin: derived`, record the union of their source
  nodes' `evidence_ids`, and copy the embedding manifest from the node vector
  they store. A later merge adds evidence but never fills a blank manifest on a
  vector it did not rewrite.
- Lens correction chunks are written with `lens_correction`/`lens_processed`,
  stable `source_id`/`content_hash`/`evidence_id`, locator and content kind, and
  the embedding manifest. They are never re-processed by the watcher.

**Usage per cycle:**
- Before R1 thinking → query Qdrant for semantically similar existing nodes and inject as context (current run only unless `--shared`)

**UI stats:** header shows `● qdrant  vectors: N` when connected, `○ qdrant offline` otherwise.

---

## Event Flow

```
Engine (goroutine)
  └─ emits Event{Phase, Focus, ThinkChunk, OutputChunk, ReportLine, GraphSnap}
       ↓  buffered channel (256)
  UI Update()
       ↓
  thinkBuf / outputBuf / reportBuf
       ↓
  View() → terminal panels
```

Events are dropped (not blocked) if the channel is full — the UI is never allowed to stall the engine.

---

## Stopping

- **`-cycles N`** — stop after N cycles (0 = run until killed)
- **`q` / `Ctrl+C`** — graceful quit from the UI; report saves automatically

---

## Configuration

All config is loaded from environment variables or `.env`:

| Variable | Required | Default | Purpose |
|----------|----------|---------|---------|
| `OPENROUTER_API_KEY` | yes | — | LLM access; also the default embeddings key |
| `EMBEDDINGS_URL` | no | `https://openrouter.ai/api/v1/embeddings` | Full OpenAI-compatible embeddings endpoint |
| `EMBEDDINGS_KEY` | no | `OPENROUTER_API_KEY` | Embeddings API key |
| `EMBEDDINGS_MODEL` | no | `google/gemini-embedding-2` | Embedding model |
| `EMBEDDINGS_DIM` | no | `3072` | Expected vector size; must match the collection |
| `QDRANT_URL` | no | `http://localhost:6333` | Vector store |
| `KAE_CHECKPOINT_DIR` | no | `.kae-checkpoints` | Per-run embed/upsert checkpoints; empty disables |

CLI flags override model and cycle settings at runtime. See `./kae --help`.

---

## Setup

```bash
./setup.sh   # installs deps, builds binary, starts Qdrant in Docker
./kae        # run with defaults
./kae -seed "quantum entanglement" -cycles 10 -debug
```

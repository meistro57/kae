# KAE Analyzer

**Go CLI tool for analyzing Knowledge Archaeology Engine data in Qdrant**

Directly integrates with your `kae-qdrant` MCP server to query real concept graphs, anomalies, and convergence patterns.

## Features

- 📊 **List runs** - View all KAE runs with stats (23+ runs available)
- 🔍 **Analyze runs** - Deep dive into concept distributions  
- 🔗 **Compare runs** - Find convergent/divergent concepts
- ⚡ **Find anomalies** - High-weight cross-domain insights
- 🔎 **Search concepts** - Find specific ideas across runs
- 📈 **Convergence analysis** - Track how seeds evolve
- 📊 **Global stats** - Aggregate analysis across all runs
- 📤 **Export** - JSON output for further processing
- 🧾 **Audit** - Read-only collection inventory: counts, vector space, payload coverage, duplicates, recorded producer models

## Installation

```bash
cd ~/kae/kae-analyzer

# Install dependencies
go mod tidy

# Build
go build -o kae-analyzer

# Or install globally
go install
```

Local builds report `dev`. Release builds set `main.version` to the git tag and
`kae-analyzer --version` prints it.

## Quick Start

```bash
# See all runs in Qdrant
./kae-analyzer runs

# Analyze a specific run (use a run ID from 'runs' output)
./kae-analyzer analyze --run-id run_1775826869

# Compare runs for convergence
./kae-analyzer compare --runs run_1775826869,run_1775829660

# Find high-weight anomalies
./kae-analyzer anomalies --min-weight 4.0
```

## Usage

### List All Runs

```bash
./kae-analyzer runs
```

Shows table of all runs with:
- Node counts (concepts discovered)
- Anomaly counts (cross-domain insights)
- Max weight (strongest concept)
- Anomaly percentage

**Example Output:**
```
+----------------+-------+-----------+------------+-----------+
| Run ID         | Nodes | Anomalies | Max Weight | Anomaly % |
+----------------+-------+-----------+------------+-----------+
| run_1775826869 | 75    | 22        | 7.70       | 29.3%     |
| run_1775829660 | 96    | 23        | 7.28       | 24.0%     |
| run_1775831260 | 96    | 24        | 6.20       | 25.0%     |
+----------------+-------+-----------+------------+-----------+
Total runs: N
```

### Analyze Specific Run

```bash
./kae-analyzer analyze --run-id run_1775826869 --top 50
```

Shows:
- 🔝 Top concepts by weight
- ⚡ Anomaly distribution
- 📊 Cycle progression (how concepts evolved)
- 🏷️ Domain classification (ingested vs anomaly)

**Example Output:**
```
=== Analysis: run_1775826869 ===

🔝 Top Concepts by Weight:
 1. Pseudo-psychology (7.70) ⚠️
 2. Potential Function (4.90) ⚠️
 3. Quantum synchronization (4.30)
 4. Gradient Flow (4.00)

⚡ Anomalies: 22 / 75 (29.3%)

Top Anomalies:
 1. Quantum dynamical computation (weight: 2.00)
 2. Markov blankets in dissipatively coupled quantum systems (weight: 2.00)
```

### Compare Multiple Runs

```bash
./kae-analyzer compare --runs run_1775826869,run_1775829660,run_1775831260
```

Finds:
- 🔗 Convergent concepts (appear in 2+ runs)
- 🌿 Unique concepts per run
- Overlap percentage

**Example Output:**
```
=== Run Comparison ===

Comparing 3 runs:
  - run_1775826869 (75 concepts)
  - run_1775829660 (96 concepts)
  - run_1775831260 (96 concepts)

🔗 Convergent Concepts: 8 / 267 (3.0%)

Top Convergent Concepts:
 1. Pseudo-psychology (in 3/3 runs)
 2. Gradient Flow (in 2/3 runs)

🌿 Unique Concepts per Run:
  run_1775826869: 67 unique
  run_1775829660: 88 unique
  run_1775831260: 88 unique
```

This confirms **99.7% divergence** - same seed leads to completely different conceptual territories!

### Find High-Weight Anomalies

```bash
./kae-analyzer anomalies --min-weight 4.0 --limit 10
```

Shows top anomalies across all runs above weight threshold.

**Use Cases:**
- Find strongest cross-domain bridges
- Identify confabulation candidates (audit high-weight edges)
- Discover recurring anomaly patterns

### Search for Concepts

```bash
./kae-analyzer search --query "pseudo-psychology"
./kae-analyzer search --query "quantum"
```

Finds all concepts matching the query (case-insensitive) with:
- Weight, cycle, run ID
- Anomaly flag

### Convergence Analysis

```bash
./kae-analyzer convergence --seed pseudopsychology
```

Analyzes how runs with the same seed converge/diverge:
- Convergence rate (% overlap)
- Concepts appearing in multiple runs
- Run-specific trajectories

**Perfect for your 6-run pseudopsychology experiment!**

### Global Statistics

```bash
./kae-analyzer stats
```

Shows aggregate stats:
- Total runs, concepts, anomalies
- Global max weight
- Average concepts per run

### Export to JSON

```bash
./kae-analyzer export --output kae_analysis.json
```

Exports full analysis data for:
- Custom visualization (feed to D3.js, Plotly)
- TensorBoard preparation
- Further statistical analysis

### Read-Only Inventory Audit

```bash
# KAE collections (default)
./kae-analyzer audit

# Specific collections, larger sample, machine-readable
./kae-analyzer audit --collections kae_chunks,kae_nodes --sample 2000 --json

# Everything on the server
./kae-analyzer audit --all --out inventory.md
```

The audit performs no writes, repairs or migrations. It reads collection
configuration, an exact point count, and a bounded sample of points with payload
and vectors, then reports:

- point counts, vector size and distance, and whether they match KAE's expected
  embedding space (`EMBEDDINGS_MODEL` / `EMBEDDINGS_DIM`, defaults
  `google/gemini-embedding-2` and 3072);
- payload coverage (missing `text`, `source`, `run_id`), identity coverage
  (`source_id`, `evidence_id`), repeated passages keyed by stable `evidence_id`
  and split into same-run and cross-run duplicates, and a per-source
  reconciliation of stored points against `chunk_count`;
- recorded producer models (`embedding_model` / `producer`) with an explicit
  `unrecorded` count — it never infers a model from a collection name or a
  vector size;
- payload keys the auditor does not recognise, so new fields surface instead of
  being ignored;
- all-zero or missing vectors in the sample.

Sampling is explicit: collections larger than `--sample` have unmeasured tails,
and the report says so. A read-only inventory of the local deployment is
committed at `Reports/qdrant_inventory_2026-12-03.md`.

### Model-Aware Repair Planning

```bash
# What would a re-embed touch, and what would it cost?
./kae-analyzer repair-plan --collection kae_chunks

# Include points written before the embedding manifest existed
./kae-analyzer repair-plan --collection kae_chunks --include-unrecorded

# Estimate spend and export rollback material
./kae-analyzer repair-plan --collection kae_chunks --include-unrecorded \
  --price-per-mtok 0.02 --dump-originals /tmp/rollback
```

The planner is read-only. It selects a point only when its recorded model or
dimension differs from the target, or its vector is missing/zero. Points with no
recorded producer are **not** selected by default: their space cannot be proven.
If the collection's vector size differs from the target, in-place repair is
impossible and the plan says the collection must be recreated.

Output includes exact affected counts, input characters/tokens, and a cost
estimate when `--price-per-mtok` is supplied (otherwise `unknown`, never
invented). `--dump-originals` writes the exact affected points with a SHA-256;
upserting those records back is the rollback path. Sampling (`--sample N`) marks
counts as approximate.

### Retrieval Checks

```bash
# Works from the repository root or kae-analyzer/ — the nearest .env is loaded
./kae-analyzer retrieval-check --queries queries.json --collection kae_chunks

# Or without putting secrets on the command line
cd kae-analyzer && go run . retrieval-check --queries queries.json
```

```json
{"queries": [
  {"query": "independent question", "expected_sources": ["arxiv.org/abs/2401.00001"], "kind": "positive"},
  {"query": "unrelated control question", "kind": "negative"}
]}
```

Configuration follows the engine: the analyzer walks up from the working
directory to the nearest `.env` and applies only variables that are not already
set. An explicitly exported variable always wins, and loaded values are never
logged. This removes the old requirement to source the root `.env` by hand
before a retrieval run.

Each query is embedded in the configured space and searched. Positives report
the rank of the first expected source; negatives report whether the best score
stays below the negative threshold. Passages whose stored text is identical to
the query are excluded as self-matches — they prove storage, not retrieval.

Accounting is explicit:

- queries that fail to execute stay in the positive/negative denominators and
  are reported as **execution failures**, separately from retrieval misses;
- an empty result, or a negative whose only hits were self-matches, is recorded
  as **no evidence** rather than silently passing;
- hit-rate, MRR and negative pass-rate are computed over all declared queries,
  not only the ones that ran.

The negative threshold is model-specific. `google/gemini-embedding-2` has a
provisional value of `0.70`, chosen from a +0.220 observed gap on one small
corpus. It is not a universal constant. Override it with
`--negative-threshold`, or set `RETRIEVAL_NEGATIVE_THRESHOLD`. The report names
the threshold's source and says whether it was validated.

The report states its limits: a hand-written query set, hit-rate/MRR for those
queries only, and a threshold that is a chosen bound rather than ground truth.
It also reports the separation margin (weakest positive top score minus
strongest negative), which is more portable across models than an absolute
threshold. It refuses to run on an empty collection.

### Retrieval Threshold Calibration

Do not tune and evaluate on the same examples. The analyzer ships a calibration
set and an independent validation set, both including obvious counterexamples,
semantically related but unsupported questions and near misses:

```bash
./kae-analyzer retrieval-calibrate \
  --calibration testdata/retrieval/calibration.json \
  --validation testdata/retrieval/validation.json
```

The command measures scores on the calibration set, chooses a threshold that
keeps positives above it and negatives below it, then reports the result on the
validation set. It refuses to run when both paths point at the same file. The
output states that one calibration/validation pair is evidence for this corpus
and model only; changing the embedding model requires recalibration.

## Architecture

```
kae-analyzer (Go CLI)
       ↓
   Qdrant REST API (http://localhost:6333)
       ↓
   kae_nodes collection
       ↓
   KAE run data
```

The Go app queries Qdrant directly via HTTP — no MCP server, no Node.js, no spawned processes. Configure the Qdrant URL with `--qdrant` flag (default: `http://localhost:6333`).

## Real Data Examples

Use `./kae-analyzer runs` and `./kae-analyzer stats` to see current counts — the database grows with every KAE run.

## Advanced Usage

### Find Confabulation Candidates

```bash
# High-weight nodes might be confabulated
./kae-analyzer anomalies --min-weight 10.0

# Then verify sources:
# Use kae-qdrant:qdrant_search_chunks to audit passages
```

### Export for TensorBoard

```bash
# Export all data
./kae-analyzer export --output tb_data.json

# Use with future TensorBoard integration
# (will show 3D concept embedding clusters)
```

## Development

Current status: **Fully functional with real Qdrant integration** ✅

Future enhancements:
- [ ] Vector similarity search (find related concepts)
- [ ] TensorBoard projector export (3D embedding viz)
- [ ] Graph visualization output (Graphviz/DOT)
- [ ] Watch mode for live updates
- [ ] Markdown report generation
- [ ] Statistical correlation analysis

## Part of the KAE ecosystem

- **kae** — core archaeology engine (chunking, embedding, graph, Qdrant write)
- **kae-lens** — autonomous post-processing layer (synthesis, corrections, findings)
- **kae-analyzer** — CLI analysis tool (you are here)
- **mcp/kae_mcp** — MCP server exposing KAE tools to AI assistants

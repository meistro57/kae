# Qdrant inventory (`http://localhost:6333`)

- Generated: 2026-12-03T21:05:48Z
- Read-only audit: no writes, repairs or migrations were performed.
- Sampling: up to 5000 points per collection. Metrics marked `sample` cover only the sampled points; counts outside the sample are unknown.
- Expected KAE space: `google/gemini-embedding-2` (3072 dims), Cosine — from environment.

## `kae_chunks`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T19:48:11.983Z |
| Points | 109 |
| Coverage | 109 sampled of 109 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 3072×109 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | chunk×109 |
| Recorded producer | `google/gemini-embedding-2`×109 |
| Unique sources | 44 |
| Duplicate passages (evidence_id) | 18 (0 same-run, 18 cross-run) |
| Points without evidence_id | 34 |
| Points without source_id | 34 |
| Sources with chunk-count mismatch | 0 of 44 |
| Missing source | 0 |
| Missing text | 0 |
| Missing run_id | 0 |
| Lens corrections | 0 |

- Unknown payload keys: none in the sample

## `kae_nodes`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T19:48:12.070Z |
| Points | 30 |
| Coverage | 30 sampled of 30 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 3072×30 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | node×30 |
| Recorded producer | `google/gemini-embedding-2`×15, unrecorded×15 |
| Unique labels | 26 |
| Unique runs | 6 |

- Unknown payload keys: none in the sample

## `kae_meta_graph`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T19:48:12.149Z |
| Points | 27 |
| Coverage | 27 sampled of 27 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 3072×27 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | meta×27 |
| Recorded producer | unrecorded×27 |
| Unique concepts | 19 |
| Attractors (sampled) | 1 |

- Unknown payload keys: none in the sample

## Limits

- Producer model is reported only when recorded in the payload. Points written before the manifest was added have no recorded model; this audit does not guess one.
- Source versions are recorded only when the extractor knows one. Most sources expose no revision, so those points carry no `source_version` and revisions cannot be distinguished (issue #12).
- Provenance joins: new nodes/edges record `evidence_ids` (stored point IDs). Older nodes have none, so historical joins still rely on `source` and `run_id` (issue #12).
- Payload coverage, duplicates and vector checks are computed over the sample. Collections larger than the sample have unmeasured tails.
- No retrieval-quality conclusion is drawn here. Cosine similarity within one space is not evidence that the corpus answers a question.

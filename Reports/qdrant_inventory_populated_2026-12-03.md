# Qdrant inventory (`http://localhost:6333`)

- Generated: 2026-12-03T20:07:44Z
- Read-only audit: no writes, repairs or migrations were performed.
- Sampling: up to 1000 points per collection. Metrics marked `sample` cover only the sampled points; counts outside the sample are unknown.
- Expected KAE space: `google/gemini-embedding-2` (3072 dims), Cosine — from defaults.

## `kae_chunks`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T19:48:11.983Z |
| Points | 18 |
| Coverage | 18 sampled of 18 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 3072×18 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | chunk×18 |
| Recorded producer | `google/gemini-embedding-2`×18 |
| Unique sources | 11 |
| Duplicate source+text pairs | 0 (0 same-run, 0 cross-run) |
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
| Points | 5 |
| Coverage | 5 sampled of 5 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 3072×5 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | node×5 |
| Recorded producer | unrecorded×5 |
| Unique labels | 5 |
| Unique runs | 1 |

- Unknown payload keys: none in the sample

## `kae_meta_graph`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T19:48:12.149Z |
| Points | 5 |
| Coverage | 5 sampled of 5 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 3072×5 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | meta×5 |
| Recorded producer | unrecorded×5 |
| Unique concepts | 5 |
| Attractors (sampled) | 0 |

- Unknown payload keys: none in the sample

## Limits

- Producer model is reported only when recorded in the payload. Points written before the manifest was added have no recorded model; this audit does not guess one.
- Source versions are not recorded: the payload has a `source` URL/title but no version or content hash, so repeated sources cannot be distinguished by revision (issue #12).
- Provenance joins are limited to `source` and `run_id`: there is no stable source identity shared by chunks and nodes, so a source-to-graph join is approximate (issue #12).
- Payload coverage, duplicates and vector checks are computed over the sample. Collections larger than the sample have unmeasured tails.
- No retrieval-quality conclusion is drawn here. Cosine similarity within one space is not evidence that the corpus answers a question.

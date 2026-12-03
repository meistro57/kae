# Qdrant inventory (`http://localhost:6333`)

- Generated: 2026-12-03T19:48:42Z
- Read-only audit: no writes, repairs or migrations were performed.
- Sampling: up to 1000 points per collection. Metrics marked `sample` cover only the sampled points; counts outside the sample are unknown.
- Expected KAE space: `google/gemini-embedding-2` (3072 dims), Cosine — from defaults.

## `kae_chunks`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T19:48:11.983Z |
| Points | 0 |
| Coverage | 0 sampled of 0 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | none observed |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | unknown |
| Recorded producer | unknown |

- Unknown payload keys: none in the sample

## `kae_nodes`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T19:48:12.070Z |
| Points | 0 |
| Coverage | 0 sampled of 0 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | none observed |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | unknown |
| Recorded producer | unknown |

- Unknown payload keys: none in the sample

## `kae_meta_graph`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T19:48:12.149Z |
| Points | 0 |
| Coverage | 0 sampled of 0 (all) |
| Vector size | 3072 (matches expected) |
| Distance | Cosine |
| Sample vector dims | none observed |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | unknown |
| Recorded producer | unknown |

- Unknown payload keys: none in the sample

## Limits

- Producer model is reported only when recorded in the payload. Points written before the manifest was added have no recorded model; this audit does not guess one.
- Payload coverage, duplicates and vector checks are computed over the sample. Collections larger than the sample have unmeasured tails.
- No retrieval-quality conclusion is drawn here. Cosine similarity within one space is not evidence that the corpus answers a question.

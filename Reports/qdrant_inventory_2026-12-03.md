# Qdrant inventory (`http://localhost:6333`)

- Generated: 2026-12-03T19:42:55Z
- Read-only audit: no writes, repairs or migrations were performed.
- Sampling: up to 1000 points per collection. Metrics marked `sample` cover only the sampled points; counts outside the sample are unknown.
- Expected KAE space: `openai/text-embedding-3-small` (1536 dims), Cosine — from defaults.

> **Pre-reset snapshot.** These collections were subsequently archived to
> `~/.kae-backups/2026-12-03-pre-gemini/` and recreated at 3072 dimensions for
> `google/gemini-embedding-2`. This file is the record of the 1536-dim state
> before that reset, not a description of the current deployment.

## Summary (read-only, 2026-12-03)

- **KAE collections match the expected space.** `kae_chunks` (484 points),
  `kae_nodes` (149) and `kae_meta_graph` (148) are 1536-dim, Cosine, with no
  missing or all-zero vectors in the audited set.
- **Producer model is not recorded on old KAE points.** All 484 sampled chunk
  vectors predate the embedding manifest (`embedding_model`), so the producing
  model is unknown. New writes carry `embedding_model`, `embedding_dims` and
  `embedding_space`; a later audit can verify them.
- **Duplication is measured, not cleaned.** `kae_chunks` contains 107 repeated
  `source`+`text` pairs among 484 points: 47 within a run and 60 across runs.
  Cross-run repetition may be legitimate run history; nothing was deleted or
  rewritten.
- **Meta-Bridge and FIELDWORK live in another space.** `mb_chunks` (69,026),
  `mb_sources` (142) and `fieldwork` (645) are 3072-dim. They cannot be searched
  or repaired with KAE's 1536-dim queries, and their similarity scores are not
  comparable to KAE's even though both use cosine.
- **FIELDWORK records its producer** (`google/gemini-embedding-2`); Meta-Bridge
  and KAE do not. The audit therefore reports producers only from payload data
  and never infers them from collection names or dimensions.
- **Chunk taxonomies do not join directly.** Meta-Bridge chunks carry
  `source_id`, `page` and `section` but no `source` or `run_id`; KAE chunks carry
  `source` and `run_id` but no locator. Joining them needs an explicit mapping.
- **No retrieval-quality claim.** This audit counts and describes; it does not
  test whether the corpus answers any question.

Reproduce (read-only):

```
cd kae-analyzer
go run . audit --collections kae_chunks,kae_nodes,kae_meta_graph,mb_chunks,mb_sources,fieldwork --sample 1000
```

## `kae_chunks`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-10-26T21:21:30.987Z |
| Points | 484 |
| Coverage | 484 sampled of 484 (all) |
| Vector size | 1536 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 1536×484 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | chunk×484 |
| Recorded producer | unrecorded×484 |
| Unique sources | 238 |
| Duplicate source+text pairs | 107 (47 same-run, 60 cross-run) |
| Missing source | 0 |
| Missing text | 0 |
| Missing run_id | 0 |
| Lens corrections | 0 |

- Unknown payload keys: none in the sample

## `kae_nodes`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-10-26T21:21:31.071Z |
| Points | 149 |
| Coverage | 149 sampled of 149 (all) |
| Vector size | 1536 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 1536×149 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | node×149 |
| Recorded producer | unrecorded×149 |
| Unique labels | 148 |
| Unique runs | 4 |

- Unknown payload keys: none in the sample

## `kae_meta_graph`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-10-26T21:21:31.153Z |
| Points | 148 |
| Coverage | 148 sampled of 148 (all) |
| Vector size | 1536 (matches expected) |
| Distance | Cosine |
| Sample vector dims | 1536×148 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | meta×148 |
| Recorded producer | unrecorded×148 |
| Unique concepts | 135 |
| Attractors (sampled) | 0 |

- Unknown payload keys: none in the sample

## `mb_chunks`

| Item | Observed |
|---|---|
| Status | green |
| Created | unknown |
| Points | 69026 |
| Coverage | 1000 sampled of 69026 |
| Vector size | 3072 (expected 1536 — mismatch) |
| Distance | Cosine |
| Sample vector dims | 3072×1000 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | chunk×1000 |
| Recorded producer | unrecorded×1000 |
| Unique sources | 0 |
| Duplicate source+text pairs | 0 (0 same-run, 0 cross-run) |
| Missing source | 1000 |
| Missing text | 0 |
| Missing run_id | 1000 |
| Lens corrections | 0 |

- Unknown payload keys: `book_title`, `chapter`, `chapter_title`, `entity_type`, `graphability_extracted`, `graphability_gap`, `graphability_score`, `index`, `page`, `source_id`, `token_est`

## `mb_sources`

| Item | Observed |
|---|---|
| Status | green |
| Created | unknown |
| Points | 142 |
| Coverage | 142 sampled of 142 (all) |
| Vector size | 3072 (expected 1536 — mismatch) |
| Distance | Cosine |
| Sample vector dims | 3072×142 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | unknown×142 |
| Recorded producer | unrecorded×142 |

- Unknown payload keys: `author`, `channel_type`, `chunk_count`, `claim_count`, `entity_type`, `id`, `ingested_at`, `medium`, `note`, `region`, `source_path`, `title`, `tradition`, `year`

## `fieldwork`

| Item | Observed |
|---|---|
| Status | green |
| Created | 2026-12-03T16:38:18.191Z |
| Points | 645 |
| Coverage | 645 sampled of 645 (all) |
| Vector size | 3072 (expected 1536 — mismatch) |
| Distance | Cosine |
| Sample vector dims | 3072×645 |
| Missing vectors | 0 |
| All-zero vectors | 0 |
| Point kinds | unknown×645 |
| Recorded producer | `google/gemini-embedding-2`×645 |

- Unknown payload keys: `abstract`, `arxiv_id`, `authors`, `caption`, `categories`, `chart_index`, `chart_name`, `chunk_index`, `chunk_text`, `context_after`, `context_before`, `ingested_at`, `latex_blocks`, `parsed_path`, `pdf_url`, `point_type`, `section`, `submitted_at`, `title`, `token_count`

## Limits

- Producer model is reported only when recorded in the payload. Points written before the manifest was added have no recorded model; this audit does not guess one.
- Payload coverage, duplicates and vector checks are computed over the sample. Collections larger than the sample have unmeasured tails.
- No retrieval-quality conclusion is drawn here. Cosine similarity within one space is not evidence that the corpus answers a question.

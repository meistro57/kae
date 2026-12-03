# Provenance and manifest audit — 2026-12-03

Read-only investigation of the live KAE deployment, prompted by the live-test
findings. Nothing here resets a collection, re-embeds data, or writes a point.
The before and after snapshots were produced with `kae-analyzer audit`
(`Reports/provenance_audit_after_2026-12-03.md` is the after snapshot).

## Observed state (before and after testing)

| Collection | Points | Vector size | Producer recorded | Missing identity |
|---|---:|---|---|---|
| `kae_chunks` | 109 | 3072 (matches) | `google/gemini-embedding-2` ×109 | 34 without `source_id`/`evidence_id` |
| `kae_nodes` | 30 | 3072 (matches) | recorded ×15, unrecorded ×15 | not applicable |
| `kae_meta_graph` | 27 | 3072 (matches) | unrecorded ×27 | no `evidence_ids` |

All vectors are 3072-dimensional, non-zero and in the expected
`google/gemini-embedding-2:3072:Cosine:v1` space. The vectors are healthy; the
gap is metadata, not embeddings.

The before and after snapshots are identical. The retrieval checks and
calibration read the corpus and wrote nothing.

## Attribution: historical versus active

### 34 chunks without `source_id`/`evidence_id` — historical

All 34 belong to the two earliest runs in the collection
(`run_1796328306`, `run_1796328997`). Every later run's chunks carry stable
identity. The chunk writer has copied `source_id`/`content_hash`/`evidence_id`
from the identity layer since commit `32658f3`, and there is no other chunk
write path in the engine. These points were written before that code was in the
running binary; they cannot acquire identity retroactively without inventing it.

### 15 nodes without a recorded producer — historical

They belong to the three earliest node-writing runs
(`run_1796328306`, `run_1796328997`, `run_1796329062`). The three later runs in
the same session wrote 15 nodes with a complete manifest. Both current node
writers (topic node in the embed phase and graph sync in `engine.go`) set
`embedding_model`, `embedding_dims` and `embedding_space`. No active node writer
omits the manifest.

### 27 meta-graph points without a recorded producer — active writer defect

This was not historical. `store.MetaNodeRecord` had no manifest fields and
`UpsertMetaNode` never wrote them, from the first version of the meta-graph until
this change. Every meta point was therefore unrecorded by construction.

Fixed in this change:

- `MetaNodeRecord` carries `EmbeddingModel`, `EmbeddingDims` and
  `EmbeddingSpace`, `Origin` and `EvidenceIDs`.
- New meta-nodes copy the manifest of the node vector they store and cite that
  node's evidence IDs; they are marked `origin=derived`.
- A merge into an existing meta-node unions the new evidence IDs but never fills
  a blank manifest. The existing vector was not rewritten, so assigning the
  merging node's producer would fabricate provenance.
- `ScrollRunNodes` now reads the node manifest and evidence, so the merge layer
  does not drop fields it needs.

### Lens correction chunks — active writer defect

`kae-lens` correction chunks were written with `source=lens_correction` only: no
`source_id`, `content_hash`, `evidence_id`, locator, or embedding manifest. No
corrections exist in the current collection (`lens_correction=0`), so this did
not show up in the counts, but the writer was still defective.

Fixed in this change: `correctionChunkPayload` adds stable identity derived from
the correction text and its source point IDs, `chunk_index`/`chunk_count`,
`coverage=unknown`, `content_kind=generated_summary`, extractor/chunker
revisions, and `embedding_model`/`embedding_dims`/`embedding_space`. The model
and dimension come from the configured embedding client and the returned vector
length; unknown values are omitted, not guessed.

## Historical data policy

No historical backfill was performed and none should be inferred:

- The 34 old chunks stay without identity.
- The 15 old nodes stay without a producer.
- The 27 existing meta points keep their blank manifest even when a later merge
  updates their occurrences.
- `kae-analyzer repair-plan` still excludes unrecorded points by default,
  because their space cannot be proven.

Any future re-ingest or repair that touches these points must write the manifest
from the actual producer at that time.

## Retrieval calibration evidence

A bounded live check (`Reports/retrieval_check_2026-12-03_after.md`) reproduced
the earlier Gemini Embedding 2 result with configuration loaded from the root
`.env` and no exported variables:

- positives: 4/4 at rank 1, weakest top score 0.785;
- obvious negatives: 3/3 below 0.70, strongest 0.565;
- separation: +0.220.

A separate calibration/validation run
(`Reports/retrieval_calibration_2026-12-03.md`) shows why 0.70 is not a
universal constant. On a calibration set that includes near misses, the chosen
threshold was 0.754. On an independent validation set it passed 5/5 negatives,
but the weakest positive (0.734) still scored below the strongest negative
(0.753): the classes overlap. A threshold can screen obvious counterexamples; it
does not establish relevance for semantically related, unsupported questions.

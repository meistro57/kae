# Retrieval threshold calibration: `kae_chunks`

- Generated: 2026-12-03T21:06:48Z
- Query space: `google/gemini-embedding-2:3072:Cosine:v1`
- Calibration set: `testdata/retrieval/calibration.json`
- Validation set: `testdata/retrieval/validation.json`
- Chosen negative threshold: **0.754**
- Every calibration positive kept above the threshold: true

## Calibration scores

- Queries: 9 (4 positive scores, 5 negative scores)
- Execution failures: 0, empty results: 0
- Weakest positive top score: 0.785
- Strongest negative top score: 0.723
- Separation margin: +0.062

- the threshold is a boundary inside this set's observed gap, not a property of the model

## Validation result (independent set)

- Queries: 9 (4 positive, 5 negative), top-5
- Execution failures: 0
- Positive hit rate: 4/4 (1.00), MRR 0.65
- Negative pass rate: 5/5 (1.00) below 0.754
- Separation: weakest positive 0.734 vs strongest negative 0.753 (margin -0.019)

## Limits

- The threshold is chosen from one calibration set and shown on one validation set. That is evidence for this corpus and model, not a universal constant.
- The threshold classifies negatives only. A positive query is still scored by whether an expected source appears in the top results.
- Absolute cosine values differ by model; a threshold must be recalibrated when the embedding model changes.

## Warnings

- validation shows score overlap: the weakest positive top score (0.734) is below the strongest negative (0.753). No single threshold separates these examples, so the threshold classifies negatives but does not establish relevance
- one calibration/validation pair is not statistical evidence; collect more independent examples before treating this threshold as general

# Retrieval check: `kae_chunks`

- Generated: 2026-12-03T20:23:46Z
- Query space: `google/gemini-embedding-2:3072:Cosine:v1`
- Corpus points: 85
- Queries: 7 (4 positive, 3 negative), top-5

| Query | Kind | Result | Top source | Top score |
|---|---|---|---|---|
| How did ancient Greek thinkers approach the relationship ... | positive | hit @1 | https://doi.org/10.1111/j.1746-8361.1... | 0.864 |
| What did Greek philosophers think about pleasure? | positive | hit @1 | https://doi.org/10.1017/cbo9780511667510 | 0.785 |
| What role did hope play in ancient Greek ethics? | positive | hit @1 | https://doi.org/10.1007/978-3-030-464... | 0.878 |
| How is dietetics connected to ancient Greek medicine? | positive | hit @1 | https://pubmed.ncbi.nlm.nih.gov/11464... | 0.788 |
| How do modern JavaScript bundlers handle tree shaking? | negative | too similar | https://pubmed.ncbi.nlm.nih.gov/40814... | 0.542 |
| What is the boiling point of liquid nitrogen at sea level? | negative | too similar | https://pubmed.ncbi.nlm.nih.gov/18499... | 0.565 |
| How do I configure a PostgreSQL replication slot? | negative | too similar | https://pubmed.ncbi.nlm.nih.gov/40814... | 0.506 |

**Positive queries:** 4/4 hit (hit-rate 1.00), MRR 1.00
**Negative queries:** 0/3 below 0.50 (max score 0.565)
**Separation:** weakest positive top score 0.785 vs strongest negative 0.565 (margin +0.220)

## Limits

- The query set is hand-written for this check. Hit-rate and MRR describe these queries, not the corpus.
- A positive hit means an expected source substring appeared in the top 5; it does not prove the passage answers the question.
- Negatives pass by score threshold (0.50), which is a chosen bound, not ground truth. Absolute cosine values are model-specific; the separation margin above is the more portable signal.
- Self-matching passages (stored text identical to the query) are excluded; they prove storage, not retrieval.
- No claim is made about coverage outside this query set or about sources that never appear.

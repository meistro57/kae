# KAE Feedback Loop Architecture

> **Historical design note (2026-04-17).** Architecture proposal; kept for
> provenance. Parts of it have since been implemented or superseded. Current
> behaviour is documented in `README.md` and `agents.md`.

## 🎯 Overview
The KAE Feedback Loop connects **KAE Lens** quality control findings back to **KAE** ingestion, creating a self-improving knowledge archaeology system.

## 📊 Current State (Discovered 2026-04-17)

### What We Have
✅ **KAE Lens** - Automated quality control system
  - 161 findings stored in `kae_lens_findings` collection
  - Detects: anomalies, connections, clusters
  - Identifies contamination with 90-95% confidence
  - Flags: title-content mismatches, duplicates, metadata errors

✅ **Contamination Detection**
  - 6 major contamination patterns identified
  - 21+ specific contaminated point IDs mapped
  - Root cause: Project Gutenberg title-content mismatches

✅ **Vectoreology Analysis**
  - Domain bridge/moat analysis functional
  - Cross-run convergence tracking working
  - Meta-graph structure defined (but empty)

### What's Missing
❌ **No Feedback Loop** - Findings don't flow back to KAE
❌ **Empty Meta-Graph** - `kae_meta_graph` collection has 0 vectors
❌ **No Chunk Flagging** - Contaminated chunks not marked
❌ **No Gutenberg Blacklist** - Same bad books will be reingested
❌ **No Remediation Queue** - Lens findings require manual review

## 🔄 Proposed Feedback Loop Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                         KAE RUN                             │
│  ┌──────────┐   ┌──────────┐   ┌──────────────┐            │
│  │ Ingest   │──→│ Build    │──→│ Extract      │            │
│  │ Sources  │   │ Graph    │   │ Nodes        │            │
│  └──────────┘   └──────────┘   └──────────────┘            │
│       ↑              ↑                  │                   │
│       │              │                  ↓                   │
│       │              │          ┌──────────────┐            │
│       │              │          │ Populate     │            │
│       │              │          │ Meta-Graph   │ (MISSING)  │
│       │              │          └──────────────┘            │
└───────┼──────────────┼─────────────────┬───────────────────┘
        │              │                 │
        │              │                 ↓
        │              │         ┌──────────────┐
        │              │         │  KAE LENS    │
        │              │         │  Analysis    │
        │              │         └──────────────┘
        │              │                 │
        │              │                 ↓
        │              │         ┌──────────────────────┐
        │              │         │ Lens Findings        │
        │              │         │ • Anomalies          │
        │              │         │ • Connections        │
        │              │         │ • Clusters           │
        │              │         └──────────────────────┘
        │              │                 │
        │              │                 ↓
        │              │         ┌──────────────────────┐
        │              │         │ Remediation Queue    │
        │              │         │ (NEEDS BUILDING)     │
        │              │         └──────────────────────┘
        │              │                 │
        │              │                 ↓
        │              │         ┌──────────────────────┐
        │              │         │ Pattern Detection    │
        │              │         │ • Group similar      │
        │              │         │ • Extract symptoms   │
        │              │         │ • Build blacklists   │
        │              │         └──────────────────────┘
        │              │                 │
        │              └─────────────────┼──────────────┐
        │                                ↓              │
        │                        ┌──────────────┐       │
        │                        │ Flag Chunks  │       │
        │                        │ (contaminated│       │
        │                        │  = true)     │       │
        │                        └──────────────┘       │
        │                                               │
        │                                               │
        └───────────────────────────────────────────────┘
        (Gutenberg Blacklist)         (Exclude Flagged Chunks)
```

## 📋 Implementation Steps

### Phase 1: Chunk Flagging ✅ (IN PROGRESS)
- [x] Extract contamination patterns from Lens findings
- [x] Generate contaminated point ID map (21 IDs)
- [x] Create payload update structure
- [ ] Execute qdrant_set_payload to mark chunks

### Phase 2: Meta-Graph Population (HIGH PRIORITY)
- [ ] Investigate why `kae_meta_graph` is empty
- [ ] Check `--meta-graph` flag in KAE runs
- [ ] Verify `update_meta_graph()` is being called
- [ ] Populate cross-run concept tracking

### Phase 3: Gutenberg Blacklist (HIGH PRIORITY) - ✅ IN PROGRESS
- [x] Generate `gutenberg_blacklist.json` ✅
- [x] Copy to KAE directory ✅
- [ ] Integrate blacklist into KAE's Gutenberg selection
- [ ] Add blacklist check before book ingestion
- [ ] Log blacklist rejections

### Phase 4: Remediation Queue (MEDIUM PRIORITY)
- [ ] Build queue processor for Lens findings
- [ ] Implement auto-flagging for high-confidence anomalies
- [ ] Create review interface for ambiguous findings
- [ ] Track remediation actions

### Phase 5: Feedback Loop Integration (HIGH PRIORITY)
- [ ] Modify KAE to exclude chunks where `contamination_detected=true`
- [ ] Add `contamination_score` to chunk payload
- [ ] Filter contaminated chunks during graph building
- [ ] Track contamination stats per run

## 📁 Files Generated

### Remediation Plan
- `kae_remediation_plan.json` - Master plan with all actions
- `contamination_flagging_report.json` - Flagging results
- `contamination_flagging_queries.json` - Qdrant update queries

### Blacklists & Mappings
- `gutenberg_blacklist.json` - Books to exclude ✅
- `contaminated_point_ids.json` - ID-to-pattern mapping

### Analysis
- `KAE_FEEDBACK_LOOP_DESIGN.md` - This document ✅

## 🎯 Expected Outcomes

### Immediate (Phase 1-2)
1. 21 contaminated chunks flagged in Qdrant
2. Future KAE runs exclude flagged chunks
3. Meta-graph starts populating with cross-run concepts

### Short-term (Phase 3-4)
4. No re-ingestion of known bad Gutenberg books
5. Contamination patterns auto-detected
6. Remediation queue processes Lens findings

### Long-term (Phase 5)
7. Self-healing knowledge graph
8. Continuous quality improvement
9. Attractor concept tracking across runs
10. Automated anomaly remediation

## 💡 Key Insights

1. **KAE Lens is already working!** - It's been catching contamination all along
2. **The loop is 90% there** - Just need to wire up the feedback connections
3. **High-quality QA system** - 95% confidence on major patterns
4. **Systematic root cause** - Project Gutenberg title mismatches
5. **Solvable problem** - Blacklist + flagging = prevention

## 🚀 Next Actions

### Immediate (Today)
1. ✅ Copy gutenberg_blacklist.json to KAE directory
2. Integrate blacklist check into gutenberg.go
3. Investigate empty meta-graph issue

### This Week
4. Implement chunk filtering in KAE graph building
5. Add contamination_score field to future chunks
6. Build remediation queue processor

### This Month
7. Full feedback loop integration
8. Automated pattern detection
9. Cross-run attractor tracking
10. Quality metrics dashboard

## 📊 Metrics to Track

- **Contamination Rate**: % of chunks flagged per run
- **Blacklist Effectiveness**: # books rejected
- **Remediation Speed**: Time from detection → flagging
- **False Positive Rate**: % of incorrect flags
- **Meta-Graph Growth**: Attractor concepts over time

---

**Status**: Design Complete | Implementation: 30% | Priority: HIGH
**Last Updated**: 2026-04-17 20:00 UTC
**Next Review**: After Gutenberg blacklist integration complete

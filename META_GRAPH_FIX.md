# Meta-Graph Issue - ROOT CAUSE FOUND ✅

> **Historical session note (2026-04).** The race described below is fixed: the
> `go mergeMetaGraph(...)` call shown here was replaced by a synchronous
> `metagraph.MergeRun` call in `main.go`, so the process no longer exits before
> the merge completes. The legacy `mergeMetaGraph` helper is no longer called.
> Current behaviour is documented in `README.md`.

## 🔍 Problem
The `kae_meta_graph` collection has 0 vectors despite 7 completed runs.

## ✅ Root Cause Identified

### Code Location: `main.go` lines 208-210

```go
if !*noMetaGraph {
    go mergeMetaGraph(eng.RunID(), cfg.QdrantURL, *attractorMinRuns)
}
```

### The Issue: **Race Condition**

The meta-graph update is started in a **background goroutine** (`go` keyword), but the program exits immediately after, killing the goroutine before it can complete!

```
Program Flow:
1. KAE run completes ✅
2. Report saved ✅
3. Graph snapshot saved (if --save-graph) ✅
4. Meta-graph merge started in background goroutine 🔄
5. Program exits immediately ❌
6. Goroutine killed before completion ❌
```

## 🔧 Solution

### Option 1: Wait for Goroutine (RECOMMENDED)
```go
if !*noMetaGraph {
    fmt.Fprintln(os.Stderr, "Updating meta-graph...")
    merged, created, err := metagraph.MergeRun(eng.RunID(), cfg.QdrantURL, *attractorMinRuns)
    if err != nil {
        fmt.Fprintf(os.Stderr, "meta-graph merge error: %v\n", err)
    } else {
        fmt.Fprintf(os.Stderr, "meta-graph updated: %d merged, %d new concepts\n", merged, created)
    }
}
```

### Option 2: Use sync.WaitGroup
```go
if !*noMetaGraph {
    var wg sync.WaitGroup
    wg.Add(1)
    go func() {
        defer wg.Done()
        mergeMetaGraph(eng.RunID(), cfg.QdrantURL, *attractorMinRuns)
    }()
    wg.Wait()
}
```

### Option 3: Channel-based Completion Signal
```go
if !*noMetaGraph {
    done := make(chan bool)
    go func() {
        mergeMetaGraph(eng.RunID(), cfg.QdrantURL, *attractorMinRuns)
        done <- true
    }()
    <-done // Wait for completion
}
```

## 📋 Implementation Steps

### Step 1: Backup Current Code
```bash
cd ~/kae
cp main.go main.go.backup
```

### Step 2: Apply Fix (Option 1 - Simplest)

Replace lines 208-210 in `main.go`:

**OLD:**
```go
if !*noMetaGraph {
    go mergeMetaGraph(eng.RunID(), cfg.QdrantURL, *attractorMinRuns)
}
```

**NEW:**
```go
if !*noMetaGraph {
    fmt.Fprintln(os.Stderr, "Updating meta-graph...")
    qdrant := store.NewClient(cfg.QdrantURL)
    merged, created, err := metagraph.MergeRun(qdrant, eng.RunID(), *attractorMinRuns)
    if err != nil {
        fmt.Fprintf(os.Stderr, "meta-graph merge error: %v\n", err)
    } else {
        fmt.Fprintf(os.Stderr, "✅ Meta-graph updated: %d merged, %d new concepts\n", merged, created)
    }
}
```

### Step 3: Rebuild KAE
```bash
cd ~/kae
go build -o kae main.go
```

### Step 4: Test
```bash
./kae --seed "test meta-graph" --cycles 1
```

Expected output:
```
Updating meta-graph...
✅ Meta-graph updated: 0 merged, 15 new concepts
```

### Step 5: Verify Population
Check the kae_meta_graph collection:
```
# It should now have vectors!
```

## 🎯 Why This Happened

The goroutine was likely added for **performance** - to let the program exit faster while meta-graph processing happens in the background. However:

1. For short runs, the goroutine finishes before exit ✅
2. For long runs or multiple restarts, the goroutine gets killed ❌
3. The `mergeMetaGraph()` function prints to stderr, but if the program exits, you never see it

## 📊 Expected Results After Fix

### Before Fix:
- `kae_meta_graph`: **0 vectors** ❌
- `kae_meta_attractors` returns: "No attractors found"
- `kae_domain_analysis` returns: empty

### After Fix:
- `kae_meta_graph`: **~500+ vectors** (from 7 runs × ~70 nodes/run) ✅
- `kae_meta_attractors` returns: attractor concepts
- `kae_domain_analysis` returns: bridges and moats

## 🔄 Backfilling Historical Runs

After applying the fix, you can backfill the meta-graph with historical runs:

```bash
# For each run ID:
./kae --run-id run_1776442318 --backfill-meta-graph
./kae --run-id run_1776443301 --backfill-meta-graph
# ... etc for all 7 runs
```

(Note: This would require adding a `--backfill-meta-graph` flag, or you could write a small Go script to call `metagraph.MergeRun()` directly)

## ✅ Action Items

1. [ ] Apply the fix to `main.go`
2. [ ] Rebuild KAE
3. [ ] Test with a quick run
4. [ ] Verify meta-graph population
5. [ ] Check attractors and domain analysis
6. [ ] Optionally: Backfill historical runs

---

**Status**: ROOT CAUSE IDENTIFIED | FIX READY
**Priority**: HIGH
**Complexity**: LOW (5-line code change)
**Testing**: Quick (1 min test run)

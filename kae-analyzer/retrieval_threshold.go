package main

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Model-specific negative-similarity thresholds.
//
// Absolute cosine values are a property of the embedding model, so one default
// cannot be right for every space. The values below are provisional calibration
// points, not constants: each was chosen on one small query set for one corpus.
// Nothing here is a claim that a threshold generalises.
//
// Calibration for google/gemini-embedding-2 (2026-12-03, ancient Greek
// philosophy corpus): four positive queries hit at rank 1 with a weakest top
// score of 0.785; the strongest obvious negative scored 0.565, a +0.220 margin.
// 0.50 passed 0 of 3 negatives, 0.70 passed 3 of 3. That is a boundary chosen
// inside a 0.22-wide gap from four positives and three negatives, so it is
// recorded as provisional.
//
// It did not survive an independent validation set that includes semantically
// related but unsupported questions: at a calibrated 0.754, negatives passed
// 5/5 but the weakest validation positive (0.734) still scored below the
// strongest negative (0.753). A threshold can classify obvious counterexamples;
// it does not separate near misses. Treat 0.70 as a starting point for obvious
// negatives, not as a relevance test or a universal constant.
var modelNegativeThresholds = map[string]float64{
	"google/gemini-embedding-2": 0.70,
}

// retrievalGenericNegThreshold applies when the model has no calibration point.
const retrievalGenericNegThreshold = 0.5

// resolveNegativeThreshold returns the threshold and a human-readable source.
// Precedence: explicit flag, then environment, then model default, then generic.
// Explicit configuration always wins over the built-in table.
func resolveNegativeThreshold(model string, flagValue float64) (float64, string) {
	if flagValue > 0 {
		return flagValue, "explicit flag"
	}
	if raw := strings.TrimSpace(os.Getenv("RETRIEVAL_NEGATIVE_THRESHOLD")); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v > 0 && v < 1 {
			return v, "environment (RETRIEVAL_NEGATIVE_THRESHOLD)"
		}
	}
	key := normalizeModelKey(model)
	if v, ok := modelNegativeThresholds[key]; ok {
		return v, "provisional model default"
	}
	return retrievalGenericNegThreshold, "generic default"
}

func normalizeModelKey(model string) string {
	return strings.ToLower(strings.TrimSpace(model))
}

// modelOfSpace recovers the model name from a compact space identity such as
// "google/gemini-embedding-2:3072:Cosine:v1".
func modelOfSpace(space string) string {
	if i := strings.LastIndex(space, ":"); i > 0 {
		space = space[:i] // drop version
	}
	if i := strings.LastIndex(space, ":"); i > 0 {
		space = space[:i] // drop distance
	}
	if i := strings.LastIndex(space, ":"); i > 0 {
		space = space[:i] // drop dimensions
	}
	return space
}

// chooseThreshold picks a negative threshold from calibration scores only.
// It maximizes balanced accuracy over candidates in the observed score range,
// then prefers the candidate furthest from the nearest observed score. That
// tie-break is what makes the choice deterministic and keeps the boundary in the
// middle of the gap instead of next to an arbitrary example. The caller must
// evaluate the result on a separate set.
func chooseThreshold(positiveTops, negativeTops []float64) (float64, bool, error) {
	if len(positiveTops) == 0 || len(negativeTops) == 0 {
		return 0, false, fmt.Errorf("calibration needs both positive and negative scores")
	}

	candidateSet := map[float64]bool{0.5: true}
	for _, p := range positiveTops {
		for _, n := range negativeTops {
			if p > n {
				candidateSet[(p+n)/2] = true
			}
		}
		candidateSet[p] = true
	}
	for _, n := range negativeTops {
		candidateSet[n] = true
	}
	candidates := make([]float64, 0, len(candidateSet))
	for t := range candidateSet {
		if t > 0 && t < 1 {
			candidates = append(candidates, t)
		}
	}
	sort.Float64s(candidates)

	bestT := retrievalGenericNegThreshold
	bestBalanced := -1.0
	bestClearance := -1.0
	allPositivesKept := false

	for _, t := range candidates {
		posKept, weakestKept := 0, 1.0
		for _, p := range positiveTops {
			if p >= t {
				posKept++
				if p < weakestKept {
					weakestKept = p
				}
			}
		}
		negPassed, strongestPassed := 0, 0.0
		for _, n := range negativeTops {
			if n < t {
				negPassed++
				if n > strongestPassed {
					strongestPassed = n
				}
			}
		}
		balanced := (float64(posKept)/float64(len(positiveTops)) +
			float64(negPassed)/float64(len(negativeTops))) / 2

		clearance := -1.0
		if posKept > 0 && negPassed > 0 {
			clearance = math.Min(t-strongestPassed, weakestKept-t)
		}

		better := balanced > bestBalanced+1e-9 ||
			(balanced > bestBalanced-1e-9 && clearance > bestClearance+1e-9)
		if better {
			bestT, bestBalanced, bestClearance = t, balanced, clearance
			allPositivesKept = posKept == len(positiveTops)
		}
	}

	return bestT, allPositivesKept, nil
}

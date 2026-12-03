package lens

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// Stable identity for generated correction chunks.
//
// kae_chunks identifies evidence by source_id/content_hash/evidence_id so the
// same passage can be recognised across runs without deleting run history. The
// lens writer previously wrote corrections with none of these, which is why the
// live audit found chunks without identity. A correction is generated text, so
// its source is the set of points it was derived from, plus the text itself.
const correctionExtractor = "lens-correction-v1"

func correctionIdentity(text string, sourcePointIDs []string) (sourceID, contentHash, evidenceID string) {
	ids := append([]string{}, sourcePointIDs...)
	sort.Strings(ids)
	key := "lens-correction|" + strings.Join(ids, "|")
	sum := sha256.Sum256([]byte(key))
	sourceID = "src_" + hex.EncodeToString(sum[:8])

	norm := strings.Join(strings.Fields(text), " ")
	content := sha256.Sum256([]byte(norm))
	contentHash = hex.EncodeToString(content[:])

	ev := sha256.Sum256([]byte(sourceID + "|" + contentHash + "|0"))
	evidenceID = "ev_" + hex.EncodeToString(ev[:12])
	return sourceID, contentHash, evidenceID
}

// correctionSpace is the compact manifest recorded with a correction vector.
// An unknown model or dimension stays empty rather than being guessed.
func correctionSpace(model string, dimensions int) string {
	if model == "" || dimensions <= 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d:Cosine:v1", model, dimensions)
}

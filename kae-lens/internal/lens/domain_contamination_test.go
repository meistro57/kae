package lens

import (
	"testing"

	"github.com/qdrant/go-client/qdrant"
)

// TestLensCorrectionDoesNotContaminateDomain is a regression test for issue #7.
//
// 7d1b9f9 fixed domain contamination across kae_chunks: chunks carried the run's
// exploration TOPIC in the domain slot, producing 60%+ cross-domain false links.
// That fix introduced semantic_domain (content classification) and run_topic
// (exploration label) as separate fields.
//
// The lens writer never received that fix. It emitted the run topic under a key
// the neighbor decoder reads as a content domain, so a lens correction was read
// back with Domain == the run topic: the same contamination, reintroduced
// months later in a new artifact.
//
// This test binds to correctionRunTopicKey, the constant the writer actually
// uses. A hardcoded payload literal would pass whether or not the writer was
// fixed — which is precisely the trap a regression test must avoid.
func TestLensCorrectionDoesNotContaminateDomain(t *testing.T) {
	// Keys the decoder consults, in order, for a neighbor's content domain.
	decoderDomainKeys := []string{"domain", "semantic_domain", "topic"}

	for _, k := range decoderDomainKeys {
		if correctionRunTopicKey == k {
			t.Fatalf("the lens writer exposes the run topic under key %q, which the neighbor "+
				"decoder reads as CONTENT DOMAIN. A correction would be classified as "+
				"belonging to the exploration topic (issue #7; cf. 7d1b9f9). Use a key the "+
				"decoder does not treat as a domain.", k)
		}
	}
}

// TestLensCorrectionKeepsRunTopicSeparate asserts the payload shape end to end:
// the run topic is present under its own key and the decoder does not pick it up
// as a domain.
func TestLensCorrectionKeepsRunTopicSeparate(t *testing.T) {
	payload := map[string]*qdrant.Value{
		"source":              qdrant.NewValueString("lens_correction"),
		"text":                qdrant.NewValueString("corrected statement"),
		correctionRunTopicKey: qdrant.NewValueString("the run topic"),
	}

	// Drive the real decoder over the writer's real key.
	p := &qdrant.ScoredPoint{
		Id:      qdrant.NewID("corr-1"),
		Score:   0.9,
		Payload: payload,
	}
	ns := neighborSummaryFromPoint(p)

	if ns.Content != "corrected statement" {
		t.Fatalf("content: got %q, want the correction text", ns.Content)
	}
	if ns.Domain != "" {
		t.Fatalf("domain: got %q, want empty — a generated correction has no measured "+
			"content domain, and the run topic is not one", ns.Domain)
	}
}

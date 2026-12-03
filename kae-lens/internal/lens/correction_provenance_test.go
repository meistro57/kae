package lens

import (
	"testing"

	"github.com/meistro/kae/collections"
	"github.com/qdrant/go-client/qdrant"
)

// Regression test for the live audit finding that chunks lacked evidence/source
// identity. Lens corrections were one active writer that omitted it: they had
// no source_id, content_hash or evidence_id, and no embedding manifest, so the
// audit could only report "unknown".
func TestCorrectionChunkPayloadCarriesProvenance(t *testing.T) {
	f := &collections.LensFinding{
		Type:           "anomaly",
		Correction:     "The two passages describe different senses of 'cause'.",
		Confidence:     0.82,
		SourcePointIDs: []string{"pt_b", "pt_a"},
		Domains:        []string{"philosophy"},
		BatchID:        "batch-1",
	}

	payload := correctionChunkPayload(f, "chunk-1", "google/gemini-embedding-2", 3072)

	requireString(t, payload, "source", "lens_correction")
	requireString(t, payload, "chunk_id", "chunk-1")
	requireString(t, payload, "embedding_model", "google/gemini-embedding-2")
	requireString(t, payload, "embedding_space", "google/gemini-embedding-2:3072:Cosine:v1")
	if got := payload["embedding_dims"].GetIntegerValue(); got != 3072 {
		t.Fatalf("embedding_dims = %d, want 3072", got)
	}
	for _, key := range []string{"source_id", "content_hash", "evidence_id"} {
		if payload[key].GetStringValue() == "" {
			t.Fatalf("%s is empty; a correction must carry stable identity", key)
		}
	}
	if got := payload["chunk_count"].GetIntegerValue(); got != 1 {
		t.Fatalf("chunk_count = %d, want 1", got)
	}
	if got := payload["content_kind"].GetStringValue(); got != "generated_summary" {
		t.Fatalf("content_kind = %q", got)
	}
	if got := payload["extractor"].GetStringValue(); got != correctionExtractor {
		t.Fatalf("extractor = %q", got)
	}
	if len(payload["correction_source_ids"].GetListValue().GetValues()) != 2 {
		t.Fatalf("correction_source_ids = %v", payload["correction_source_ids"])
	}
}

func TestCorrectionIdentityIsStableAndContentSensitive(t *testing.T) {
	srcA, hashA, evA := correctionIdentity("same text", []string{"a", "b"})
	srcB, hashB, evB := correctionIdentity("same text", []string{"b", "a"})
	if srcA != srcB || hashA != hashB || evA != evB {
		t.Fatalf("identity depends on source order: %q/%q %q/%q %q/%q",
			srcA, srcB, hashA, hashB, evA, evB)
	}

	srcC, hashC, evC := correctionIdentity("different text", []string{"a", "b"})
	if hashA == hashC || evA == evC {
		t.Fatal("identity does not change with the correction text")
	}
	if srcA != srcC {
		t.Fatal("source identity should depend on the evidence set, not the wording")
	}
}

func TestCorrectionChunkPayloadOmitsUnknownManifest(t *testing.T) {
	payload := correctionChunkPayload(&collections.LensFinding{Correction: "c"}, "id", "", 0)
	for _, key := range []string{"embedding_model", "embedding_dims", "embedding_space"} {
		if _, ok := payload[key]; ok {
			t.Fatalf("%s must be absent when the producer is unknown", key)
		}
	}
}

func requireString(t *testing.T, payload map[string]*qdrant.Value, key, want string) {
	t.Helper()
	v := payload[key]
	if v == nil {
		t.Fatalf("%s is missing", key)
	}
	if got := v.GetStringValue(); got != want {
		t.Fatalf("%s = %q, want %q", key, got, want)
	}
}

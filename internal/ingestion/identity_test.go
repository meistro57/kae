package ingestion

import "testing"

// Issue #12: a passage must have an identity that survives across runs, while the
// run itself remains a separate occurrence.

func TestCanonicalSourceKeyNormalisesURLs(t *testing.T) {
	a := CanonicalSourceKey("HTTPS://Example.ORG/Path?utm_source=x&id=7#frag")
	b := CanonicalSourceKey("https://example.org/Path?id=7")
	if a != b {
		t.Fatalf("equivalent URLs produced different keys:\n%q\n%q", a, b)
	}

	c := CanonicalSourceKey("https://example.org/other?id=7")
	if a == c {
		t.Fatal("different paths must produce different keys")
	}
}

func TestCanonicalSourceIDIsStableForTitles(t *testing.T) {
	a := CanonicalSourceID("Meditations")
	b := CanonicalSourceID("  meditations ")
	if a != b {
		t.Fatalf("title identity is not case/space normalised: %q vs %q", a, b)
	}
	if a == CanonicalSourceID("Leviathan") {
		t.Fatal("different titles must not share identity")
	}
}

func TestIdentifyChunksAssignsStableEvidence(t *testing.T) {
	texts := []string{"first passage", "second passage"}
	meta := SourceMeta{
		Source:    "https://example.org/paper",
		NativeID:  "2401.00001",
		Version:   "v2",
		Coverage:  CoverageAbstractOnly,
		Rights:    "open-access",
		Extractor: ExtractorArxiv,
		Chunker:   ChunkerWords200,
		RunTopic:  "run one",
	}

	first := IdentifyChunks(texts, meta)
	if len(first) != 2 {
		t.Fatalf("got %d chunks", len(first))
	}
	for i, c := range first {
		if c.SourceID == "" || c.EvidenceID == "" || c.ContentHash == "" {
			t.Fatalf("chunk %d missing identity: %+v", i, c)
		}
		if c.ChunkIndex != i || c.ChunkCount != 2 {
			t.Fatalf("chunk %d locator = %d/%d", i, c.ChunkIndex, c.ChunkCount)
		}
		if c.Locator != "chunk 1/2" && c.Locator != "chunk 2/2" {
			t.Fatalf("chunk %d locator = %q", i, c.Locator)
		}
		if c.Coverage != CoverageAbstractOnly || c.Rights != "open-access" {
			t.Fatalf("chunk %d metadata = %q/%q", i, c.Coverage, c.Rights)
		}
		if c.RunTopic != "run one" {
			t.Fatalf("chunk %d run topic = %q", i, c.RunTopic)
		}
	}
	if first[0].EvidenceID == first[1].EvidenceID {
		t.Fatal("two passages must not share an evidence ID")
	}

	// A later run of the same source yields the same evidence identity.
	meta.RunTopic = "run two"
	second := IdentifyChunks(texts, meta)
	if first[0].EvidenceID != second[0].EvidenceID {
		t.Fatalf("evidence identity changed across runs: %q vs %q",
			first[0].EvidenceID, second[0].EvidenceID)
	}
	if first[0].SourceID != second[0].SourceID {
		t.Fatal("source identity changed across runs")
	}

	// Changed source text is a new passage, not the same evidence.
	changed := IdentifyChunks([]string{"first passage, revised"}, meta)
	if changed[0].EvidenceID == first[0].EvidenceID {
		t.Fatal("changed text must produce a new evidence ID")
	}
}

func TestTextContentHashIgnoresWhitespace(t *testing.T) {
	a := TextContentHash("hello   world\nagain")
	b := TextContentHash(" hello world again ")
	if a != b {
		t.Fatalf("hash is whitespace-sensitive: %q vs %q", a, b)
	}
	if TextContentHash("hello") == TextContentHash("hello!") {
		t.Fatal("different text must hash differently")
	}
}

func TestVersionFromArxivID(t *testing.T) {
	cases := map[string]string{
		"2401.00001v2":  "v2",
		"2401.00001V10": "v10",
		"2401.00001":    "",
		"":              "",
	}
	for id, want := range cases {
		if got := VersionFromArxivID(id); got != want {
			t.Fatalf("VersionFromArxivID(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestIdentifyChunksLeavesUnknownsEmpty(t *testing.T) {
	chunks := IdentifyChunks([]string{"text"}, SourceMeta{Source: "some title"})
	if chunks[0].Coverage != CoverageUnknown {
		t.Fatalf("coverage = %q, want unknown", chunks[0].Coverage)
	}
	if chunks[0].SourceVersion != "" || chunks[0].Rights != "" {
		t.Fatalf("unknown metadata must stay empty: %+v", chunks[0])
	}
}

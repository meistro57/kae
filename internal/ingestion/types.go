package ingestion

// SourceChunk is a piece of text from any ingestion source.
//
// RunTopic and SemanticDomain describe the run and the content. The identity
// fields below are stable across runs (see identity.go); ChunkIndex/ChunkCount
// are the locator within the source. Unknown metadata is left empty and stored
// as unknown, never invented.
type SourceChunk struct {
	Text             string
	Source           string  // URL or title
	RunTopic         string  // what the run is currently exploring (run-level metadata)
	SemanticDomain   string  // what this chunk is actually about (content classification)
	DomainConfidence float64 // classifier confidence 0.0–1.0

	SourceID       string // canonical document identity, stable across runs
	SourceNativeID string // publisher ID when known (arXiv ID, PMID, DOI, Gutenberg ID)
	SourceVersion  string // revision when known; empty = unknown
	Coverage       string // abstract_only | full_text | partial | unknown
	ContentKind    string // primary_text | abstract | generated_summary | unknown
	Rights         string // licence/rights when known; empty = unknown
	Extractor      string // extractor revision
	Chunker        string // chunker revision

	ChunkIndex  int    // 0-based position in the source
	ChunkCount  int    // how many chunks this source produced
	Locator     string // "chunk i/n" — the only locator actually known
	ContentHash string // SHA-256 of the normalised chunk text
	EvidenceID  string // stable passage identity across runs
}

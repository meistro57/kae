package ingestion

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Source identity and provenance (issue #12).
//
// A chunk's point ID is a run occurrence: it is derived from run/topic/index and
// therefore differs every time the same source is ingested. The identity fields
// below are stable across runs, so the same passage can be recognised as the
// same evidence without deleting legitimate run history.

const (
	CoverageAbstractOnly = "abstract_only"
	CoverageFullText     = "full_text"
	CoveragePartial      = "partial"
	CoverageUnknown      = "unknown"
)

const (
	ContentPrimaryText      = "primary_text"
	ContentAbstract         = "abstract"
	ContentGeneratedSummary = "generated_summary"
	ContentUnknown          = "unknown"
)

// Extractor revisions describe how the text was obtained. Bump a revision when
// the extraction behaviour changes, so a re-ingest is traceable.
const (
	ExtractorWikipedia       = "wikipedia-extract-v1"
	ExtractorArxiv           = "arxiv-atom-v1"
	ExtractorGutenberg       = "gutenberg-gutendex-v1"
	ExtractorSemanticScholar = "semanticscholar-api-v1"
	ExtractorOpenAlex        = "openalex-api-v1"
	ExtractorCORE            = "core-api-v1"
	ExtractorPubMed          = "pubmed-eutils-v1"
)

// Chunker revisions describe the windowing. Bump when size/overlap changes.
const (
	ChunkerWords200 = "words-200-30-v1"
	ChunkerWords300 = "words-300-50-v1"
)

// SourceMeta describes the document a set of chunks came from. Unknown values
// stay empty and are stored as unknown rather than guessed.
type SourceMeta struct {
	Source      string // URL or title, as reported by the source
	NativeID    string // publisher ID when known (arXiv ID, PMID, DOI, Gutenberg ID)
	Version     string // revision when known ("v2", "revision 123"); empty = unknown
	Coverage    string // coverage_* constant; empty = unknown
	ContentKind string // content_* constant; empty = primary text
	Rights      string // licence/rights when known; empty = unknown
	Extractor   string // extractor revision
	Chunker     string // chunker revision
	RunTopic    string // run-level topic (not an identity)
}

var arxivVersionRE = regexp.MustCompile(`(?i)v(\d+)$`)

// VersionFromArxivID returns "vN" when the ID carries a version suffix.
func VersionFromArxivID(id string) string {
	m := arxivVersionRE.FindStringSubmatch(strings.TrimSpace(id))
	if len(m) == 2 {
		return "v" + m[1]
	}
	return ""
}

// IdentifyChunks assigns stable identities to chunk texts. ChunkIndex and
// ChunkCount are the locator; no page or character offset is invented.
func IdentifyChunks(texts []string, meta SourceMeta) []SourceChunk {
	sourceID := CanonicalSourceID(meta.Source)
	coverage := meta.Coverage
	if coverage == "" {
		coverage = CoverageUnknown
	}
	contentKind := meta.ContentKind
	if contentKind == "" {
		contentKind = ContentPrimaryText
	}

	out := make([]SourceChunk, 0, len(texts))
	for i, text := range texts {
		h := TextContentHash(text)
		out = append(out, SourceChunk{
			Text:           text,
			Source:         meta.Source,
			RunTopic:       meta.RunTopic,
			SourceID:       sourceID,
			SourceNativeID: meta.NativeID,
			SourceVersion:  meta.Version,
			Coverage:       coverage,
			ContentKind:    contentKind,
			Rights:         meta.Rights,
			Extractor:      meta.Extractor,
			Chunker:        meta.Chunker,
			ChunkIndex:     i,
			ChunkCount:     len(texts),
			ContentHash:    h,
			EvidenceID:     EvidenceID(sourceID, h, i),
			Locator:        fmt.Sprintf("chunk %d/%d", i+1, len(texts)),
		})
	}
	return out
}

// CanonicalSourceID derives a stable identity from a URL or title. URLs are
// normalised (scheme/host case, fragment, tracking parameters); titles fall back
// to a normalised title key because no stronger identity is available.
func CanonicalSourceID(source string) string {
	sum := sha256.Sum256([]byte(CanonicalSourceKey(source)))
	return "src_" + hex.EncodeToString(sum[:8])
}

// CanonicalSourceKey exposes the normalised form for debugging and tests.
func CanonicalSourceKey(source string) string {
	s := strings.TrimSpace(source)
	if s == "" {
		return "empty:"
	}
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		u.Scheme = strings.ToLower(u.Scheme)
		u.Host = strings.ToLower(u.Host)
		u.Fragment = ""
		q := u.Query()
		for k := range q {
			if strings.HasPrefix(strings.ToLower(k), "utm_") {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
		return u.String()
	}
	return "title:" + strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// TextContentHash is a stable hash of the chunk text with whitespace collapsed.
func TextContentHash(text string) string {
	norm := strings.Join(strings.Fields(text), " ")
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

// EvidenceID identifies a passage across runs. It includes the chunk index so
// two identical passages in one document remain distinct.
func EvidenceID(sourceID, contentHash string, index int) string {
	sum := sha256.Sum256([]byte(sourceID + "|" + contentHash + "|" + strconv.Itoa(index)))
	return "ev_" + hex.EncodeToString(sum[:12])
}

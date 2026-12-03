package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/meistro57/kae/internal/graph"
	"github.com/meistro57/kae/internal/ingestion"
	"github.com/meistro57/kae/internal/store"
)

// embedBatchSize is how many chunks are embedded and written per request.
const embedBatchSize = 20

// Embed phase outcomes. "partial" means some chunks were verified in Qdrant and
// others were not; "failed" means none were.
const (
	EmbedStatusComplete = "complete"
	EmbedStatusPartial  = "partial"
	EmbedStatusFailed   = "failed"
)

const (
	// verifyAttempts bounds readback retries before a batch is declared unverified.
	verifyAttempts = 3
	// replaceAttempts bounds the repair attempt for points Qdrant accepted but
	// did not serve back.
	replaceAttempts = 2
)

// verifyRetryDelay is a variable so tests can keep retry paths fast.
var verifyRetryDelay = 100 * time.Millisecond

// EmbedStats records what an embed/upsert phase actually achieved. Counts are
// facts about this phase, not estimates: Written means Qdrant acknowledged
// completion, Verified means the points were read back.
type EmbedStats struct {
	Expected int
	Embedded int
	Written  int
	Verified int
	Failed   int
	Status   string
	Err      error

	// VerifiedChunks holds only chunks proven to be stored. Downstream
	// provenance (graph nodes) must be derived from this slice, never from the
	// chunks that were merely requested.
	VerifiedChunks []ingestion.SourceChunk

	// VerifiedPointIDs are the stored Qdrant point IDs for those chunks, used
	// when a graph node cites its evidence (issue #12).
	VerifiedPointIDs []string
}

// Summary renders one human-readable line for logs and dashboards.
func (s *EmbedStats) Summary() string {
	return fmt.Sprintf("embed %s: %d expected, %d embedded, %d written, %d verified, %d failed",
		s.Status, s.Expected, s.Embedded, s.Written, s.Verified, s.Failed)
}

// embedCheckpoint records the chunk IDs of a (run, topic) embed phase that were
// verified in Qdrant. Chunk IDs are deterministic for a run/topic/index, so a
// retry is an idempotent replacement of the same points; a failed later write
// leaves previously stored points untouched.
type embedCheckpoint struct {
	Path      string    `json:"-"`
	RunID     string    `json:"run_id"`
	Topic     string    `json:"topic"`
	Expected  int       `json:"expected"`
	Verified  []string  `json:"verified_ids"`
	UpdatedAt time.Time `json:"updated_at"`

	seen map[string]bool
}

func newEmbedCheckpoint(runID, topic, path string) *embedCheckpoint {
	return &embedCheckpoint{
		Path:  path,
		RunID: runID,
		Topic: topic,
		seen:  make(map[string]bool),
	}
}

func (c *embedCheckpoint) has(id string) bool { return c.seen[id] }

func (c *embedCheckpoint) add(ids ...string) {
	for _, id := range ids {
		if !c.seen[id] {
			c.seen[id] = true
		}
	}
}

func (c *embedCheckpoint) sync() {
	c.Verified = c.Verified[:0]
	for id := range c.seen {
		c.Verified = append(c.Verified, id)
	}
	sort.Strings(c.Verified)
}

// save writes the checkpoint atomically (temp file + rename) so an interrupted
// save cannot leave a half-written file behind.
func (c *embedCheckpoint) save() error {
	if c.Path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
		return err
	}
	c.sync()
	c.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.Path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.Path)
}

func (e *Engine) embedCheckpointPath(topic string) string {
	dir := strings.TrimSpace(e.cfg.CheckpointDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%s.json", e.runID, slugify(topic)))
}

func (e *Engine) loadEmbedCheckpoint(topic string) *embedCheckpoint {
	cp := newEmbedCheckpoint(e.runID, topic, e.embedCheckpointPath(topic))
	if cp.Path == "" {
		return cp
	}
	data, err := os.ReadFile(cp.Path)
	if err != nil {
		return cp
	}
	var disk embedCheckpoint
	if err := json.Unmarshal(data, &disk); err != nil {
		e.emit(Event{Phase: PhaseEmbed,
			OutputChunk: fmt.Sprintf("ignoring unreadable checkpoint %s: %v", cp.Path, err)})
		return cp
	}
	if disk.RunID != e.runID || disk.Topic != topic {
		return cp
	}
	cp.add(disk.Verified...)
	cp.sync()
	return cp
}

// embedPhase embeds the ingested chunks, writes them in bounded batches, and
// verifies each batch by reading it back. Failures are reported through the
// returned stats instead of being swallowed, and only verified chunks are used
// as provenance for the topic node.
func (e *Engine) embedPhase(topic string, chunks []ingestion.SourceChunk) *EmbedStats {
	stats := &EmbedStats{Expected: len(chunks), Status: EmbedStatusComplete}
	e.emit(Event{Phase: PhaseEmbed, Focus: topic,
		OutputChunk: fmt.Sprintf("Embedding %d chunks...", len(chunks))})

	if len(chunks) == 0 {
		return stats
	}

	// Writing vectors from one space into a collection built for another
	// produces records that look valid but cannot be searched correctly.
	if dim := e.embedder.Dimensions(); dim != e.qdrant.Dimensions() {
		stats.Status = EmbedStatusFailed
		stats.Err = fmt.Errorf(
			"embedding space mismatch: embedder produces %d dims, Qdrant client expects %d — refusing to write",
			dim, e.qdrant.Dimensions())
		stats.Failed = len(chunks)
		return stats
	}

	cp := e.loadEmbedCheckpoint(topic)
	slug := slugify(topic)
	manifest := e.embedder.Manifest()

	for start := 0; start < len(chunks); start += embedBatchSize {
		end := start + embedBatchSize
		if end > len(chunks) {
			end = len(chunks)
		}
		batch := chunks[start:end]

		ids := make([]string, len(batch))
		var pending []int
		for j := range batch {
			ids[j] = chunkID(e.runID, slug, start+j)
			if !cp.has(ids[j]) {
				pending = append(pending, j)
			}
		}

		// Entire batch already embedded and verified in an earlier attempt.
		if len(pending) == 0 {
			stats.Embedded += len(batch)
			stats.Written += len(batch)
			stats.Verified += len(batch)
			stats.VerifiedChunks = append(stats.VerifiedChunks, batch...)
			for j := range batch {
				stats.VerifiedPointIDs = append(stats.VerifiedPointIDs,
					strconv.FormatUint(store.PointIDOf(ids[j]), 10))
			}
			continue
		}

		texts := make([]string, len(pending))
		sources := make([]string, len(pending))
		for k, j := range pending {
			texts[k] = batch[j].Text
			sources[k] = batch[j].Source
		}

		vecs, err := e.embedder.EmbedBatch(texts)
		if err == nil && len(vecs) != len(pending) {
			err = fmt.Errorf("embedder returned %d vectors for %d chunks", len(vecs), len(pending))
		}
		if err != nil {
			stats.Failed += len(pending)
			stats.Err = fmt.Errorf("embed chunks %d-%d: %w", start, end-1, err)
			e.emit(Event{Phase: PhaseEmbed, Focus: topic, OutputChunk: stats.Err.Error()})
			continue
		}
		stats.Embedded += len(vecs)

		domains := ingestion.ClassifyDomainBatch(texts, sources, e.fast)

		points := make([]*store.Chunk, len(pending))
		pendingIDs := make([]string, len(pending))
		for k, j := range pending {
			pendingIDs[k] = ids[j]
			domain := ingestion.DomainResult{}
			if k < len(domains) {
				domain = domains[k]
			}
			points[k] = &store.Chunk{
				ID:               ids[j],
				Text:             batch[j].Text,
				Source:           batch[j].Source,
				RunTopic:         topic,
				SemanticDomain:   domain.Domain,
				DomainConfidence: domain.Confidence,
				RunID:            e.runID,
				Vector:           vecs[k],
				EmbeddingModel:   manifest.Model,
				EmbeddingDims:    manifest.Dimensions,
				EmbeddingSpace:   manifest.String(),
				ChunkID:          ids[j],
				PointID:          store.PointIDOf(ids[j]),
				SourceID:         batch[j].SourceID,
				SourceNativeID:   batch[j].SourceNativeID,
				SourceVersion:    batch[j].SourceVersion,
				Coverage:         batch[j].Coverage,
				ContentKind:      batch[j].ContentKind,
				Rights:           batch[j].Rights,
				Locator:          batch[j].Locator,
				ChunkIndex:       batch[j].ChunkIndex,
				ChunkCount:       batch[j].ChunkCount,
				ContentHash:      batch[j].ContentHash,
				EvidenceID:       batch[j].EvidenceID,
				Extractor:        batch[j].Extractor,
				Chunker:          batch[j].Chunker,
			}
		}
		if err := e.qdrant.StoreChunks(points); err != nil {
			stats.Failed += len(points)
			stats.Err = fmt.Errorf("store chunks %d-%d: %w", start, end-1, err)
			e.emit(Event{Phase: PhaseEmbed, Focus: topic, OutputChunk: stats.Err.Error()})
			continue
		}
		stats.Written += len(points)

		found, err := e.verifyChunks(pendingIDs)
		if err != nil {
			stats.Failed += len(points)
			stats.Err = fmt.Errorf("verify chunks %d-%d: %w", start, end-1, err)
			e.emit(Event{Phase: PhaseEmbed, Focus: topic, OutputChunk: stats.Err.Error()})
			continue
		}

		// Qdrant said "completed" but did not serve the points back. Replace
		// only the missing ones; the IDs are deterministic, so this cannot
		// duplicate or drop previously stored evidence.
		if missing := missingPoints(points, pendingIDs, found); len(missing) > 0 {
			stats.Err = e.replaceMissing(topic, missing, pendingIDs, &found)
		}

		for k, j := range pending {
			if !found[pendingIDs[k]] {
				continue
			}
			stats.Verified++
			cp.add(pendingIDs[k])
			stats.VerifiedChunks = append(stats.VerifiedChunks, batch[j])
			stats.VerifiedPointIDs = append(stats.VerifiedPointIDs,
				strconv.FormatUint(store.PointIDOf(pendingIDs[k]), 10))
		}
		if err := cp.save(); err != nil {
			e.emit(Event{Phase: PhaseEmbed, Focus: topic,
				OutputChunk: fmt.Sprintf("checkpoint save: %v", err)})
		}
	}

	stats.Failed = stats.Expected - stats.Verified
	switch {
	case stats.Verified == stats.Expected:
		stats.Status = EmbedStatusComplete
	case stats.Verified == 0:
		stats.Status = EmbedStatusFailed
		if stats.Err == nil {
			stats.Err = fmt.Errorf("no chunks verified in Qdrant (%d expected)", stats.Expected)
		}
	default:
		stats.Status = EmbedStatusPartial
		if stats.Err == nil {
			stats.Err = fmt.Errorf("%d of %d chunks were not verified", stats.Failed, stats.Expected)
		}
	}

	e.mu.Lock()
	e.sources += stats.Verified
	e.mu.Unlock()

	e.persistTopicNode(topic, stats)
	return stats
}

// replaceMissing retries the points that did not read back and re-verifies. It
// returns a non-nil error describing any points that still cannot be verified.
func (e *Engine) replaceMissing(topic string, missing []*store.Chunk, ids []string, found *map[string]bool) error {
	var lastErr error
	for attempt := 0; attempt < replaceAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(verifyRetryDelay)
		}
		if err := e.qdrant.StoreChunks(missing); err != nil {
			lastErr = err
			continue
		}
		again, err := e.verifyChunks(ids)
		if err != nil {
			lastErr = err
			continue
		}
		*found = again
		lastErr = nil
		if len(missingPoints(missing, nil, again)) == 0 {
			break
		}
	}
	if lastErr != nil {
		e.emit(Event{Phase: PhaseEmbed, Focus: topic,
			OutputChunk: fmt.Sprintf("replace missing chunks: %v", lastErr)})
		return fmt.Errorf("replace missing chunks: %w", lastErr)
	}
	if still := missingPoints(missing, nil, *found); len(still) > 0 {
		return fmt.Errorf("%d chunk(s) acknowledged by Qdrant were not readable back", len(still))
	}
	return nil
}

// verifyChunks reads IDs back from Qdrant, retrying transient read failures.
func (e *Engine) verifyChunks(ids []string) (map[string]bool, error) {
	var lastErr error
	for attempt := 0; attempt < verifyAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(verifyRetryDelay)
		}
		found, err := e.qdrant.VerifyChunks(ids)
		if err == nil {
			return found, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// missingPoints returns the points from want whose IDs were not found. ids may
// be nil, in which case each chunk's own ID is used.
func missingPoints(want []*store.Chunk, ids []string, found map[string]bool) []*store.Chunk {
	var missing []*store.Chunk
	for i, point := range want {
		id := point.ID
		if ids != nil {
			id = ids[i]
		}
		if !found[id] {
			missing = append(missing, point)
		}
	}
	return missing
}

// persistTopicNode carries this topic's verified source URLs and mean domain
// confidence onto the ingested node so the layer transition keeps the receipt.
// It is deliberately sourced from verified chunks only (issue #11).
func (e *Engine) persistTopicNode(topic string, stats *EmbedStats) {
	if len(stats.VerifiedChunks) == 0 {
		e.emit(Event{Phase: PhaseEmbed, Focus: topic,
			OutputChunk: "skipping topic node: no verified chunks"})
		return
	}

	sources := []string{}
	seenURL := map[string]bool{}
	texts := make([]string, 0, len(stats.VerifiedChunks))
	srcs := make([]string, 0, len(stats.VerifiedChunks))
	for _, c := range stats.VerifiedChunks {
		if c.Source != "" && !seenURL[c.Source] {
			seenURL[c.Source] = true
			sources = append(sources, c.Source)
		}
		texts = append(texts, c.Text)
		srcs = append(srcs, c.Source)
	}

	class := ingestion.ClassifyDomainBatch(texts, srcs, e.fast)
	sumC, nC := 0.0, 0
	for _, d := range class {
		if d.Confidence > 0 {
			sumC += d.Confidence
			nC++
		}
	}
	conf := 0.0
	if nC > 0 {
		conf = sumC / float64(nC)
	}

	topicVec, err := e.embedder.Embed(topic)
	if err != nil {
		e.emit(Event{Phase: PhaseEmbed, Focus: topic,
			OutputChunk: fmt.Sprintf("topic node skipped: %v", err)})
		return
	}

	e.graph.UpsertNode(&graph.Node{
		ID:          slugify(topic),
		Label:       topic,
		Domain:      "ingested",
		Weight:      1.0,
		Sources:     sources,
		Vector:      topicVec,
		Origin:      "primary",
		EvidenceIDs: stats.VerifiedPointIDs,
	})

	if err := e.qdrant.StoreNode(&store.NodeRecord{
		ID:               fmt.Sprintf("%s_%s", e.runID, slugify(topic)),
		Label:            topic,
		Domain:           "ingested",
		RunID:            e.runID,
		Weight:           1.0,
		Sources:          sources,
		DomainConfidence: conf,
		Cycle:            e.cycle,
		Vector:           topicVec,
		Origin:           "primary",
		EvidenceIDs:      stats.VerifiedPointIDs,
		EmbeddingModel:   e.embedder.Model(),
		EmbeddingDims:    e.embedder.Dimensions(),
		EmbeddingSpace:   e.embedder.Manifest().String(),
	}); err != nil {
		e.emit(Event{Phase: PhaseEmbed, Focus: topic,
			OutputChunk: fmt.Sprintf("topic node not persisted: %v", err)})
	}
}

// chunkID is deterministic for a run/topic/index. Stability is what makes a
// retried write an idempotent replacement of the same point.
func chunkID(runID, slug string, index int) string {
	return fmt.Sprintf("%s_%s_%d", runID, slug, index)
}

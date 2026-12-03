package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// Read-only audit of a Qdrant deployment (issue #13).
//
// Nothing in this file writes to Qdrant: only GET /collections,
// POST /points/count and POST /points/scroll (both reads) are used. The audit
// reports what the data actually says, marks unknown fields explicitly, and
// never infers a producer model from a collection name or vector size.

const (
	auditDefaultModel = "google/gemini-embedding-2"
	auditDefaultDim   = 3072
	auditDefaultList  = "kae_chunks,kae_nodes,kae_meta_graph"
)

// auditExpectedManifest is what KAE claims to write. It is compared against
// observed collection configuration; a mismatch is reported, never repaired.
type auditExpectedManifest struct {
	Model      string
	Dimensions int
	Source     string
}

// collectionAudit holds observations for one collection.
type collectionAudit struct {
	Name       string
	Status     string
	CreatedAt  string
	Points     int64
	ExactCount bool

	Sample     int
	SampledAll bool

	VectorSize int
	Distance   string

	VectorDims   map[int]int
	VectorAbsent int
	VectorZero   int

	Kinds      map[string]int
	Producers  map[string]int // recorded embedding_model / producer values
	Unrecorded int            // points with no recorded producer model

	PayloadKeys map[string]int
	UnknownKeys []string

	UniqueSources      int
	MissingSource      int
	MissingText        int
	MissingRunID       int
	DuplicatePairs     int
	DuplicateSameRun   int
	DuplicateCrossRun  int
	MissingEvidenceID  int
	MissingSourceID    int
	ChunkCountMismatch int
	ChunkCountSources  int
	LensCorrections    int
	UniqueRuns         int
	UniqueLabels       int
	UniqueConcepts     int
	Attractors         int

	Errors []string
}

type auditReport struct {
	URL         string
	GeneratedAt time.Time
	Sample      int
	Expected    auditExpectedManifest
	Collections []*collectionAudit
}

// auditKnownFields is the union of payload fields KAE and its neighbours have
// been observed to write. Anything else is reported as unknown rather than
// silently ignored.
var auditKnownFields = map[string]bool{
	// kae_chunks
	"text": true, "source": true, "run_topic": true, "semantic_domain": true,
	"domain_confidence": true, "run_id": true, "lens_correction": true,
	"lens_processed": true, "embedding_model": true, "embedding_dims": true,
	"embedding_space": true, "producer": true,
	// provenance (issue #12)
	"chunk_id": true, "point_id": true, "source_id": true, "source_native_id": true,
	"source_version": true, "coverage": true, "content_kind": true, "rights": true,
	"locator": true, "content_hash": true, "evidence_id": true, "extractor": true,
	"chunker": true, "chunk_index": true, "chunk_count": true,
	// kae_nodes
	"label": true, "domain": true, "weight": true, "anomaly": true,
	"sources": true, "cycle": true, "notes": true, "origin": true, "evidence_ids": true,
	// kae_meta_graph
	"concept": true, "first_seen": true, "total_weight": true, "avg_anomaly": true,
	"domains": true, "is_attractor": true, "occurrence_count": true,
	"run_occurrences": true,
}

func auditCmd() *cobra.Command {
	var (
		collections string
		all         bool
		sample      int
		out         string
		asJSON      bool
	)
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Read-only inventory of a Qdrant deployment",
		Long: `Inventory collections without writing anything.

Reports per collection: point counts, vector dimensions and distance, sampled
payload coverage, duplicate source/text pairs, recorded producer models, and
payload keys the auditor does not recognise. Missing producer metadata is
reported as "unknown" instead of being inferred from collection names or
dimensions.`,
		Example: `  kae-analyzer audit
  kae-analyzer audit --collections kae_chunks --sample 2000
  kae-analyzer audit --all --json --out inventory.json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			names := []string{}
			if all {
				var err error
				names, err = fetchCollectionNames()
				if err != nil {
					return err
				}
			} else {
				for _, n := range strings.Split(collections, ",") {
					if n = strings.TrimSpace(n); n != "" {
						names = append(names, n)
					}
				}
			}
			if sample <= 0 {
				return fmt.Errorf("--sample must be positive")
			}

			report, err := runAudit(names, sample)
			if err != nil {
				return err
			}

			var body string
			if asJSON {
				b, err := json.MarshalIndent(report, "", "  ")
				if err != nil {
					return err
				}
				body = string(b) + "\n"
			} else {
				body = renderAuditMarkdown(report)
			}

			if out != "" {
				if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
					return err
				}
				fmt.Fprintf(os.Stderr, "wrote %s\n", out)
				return nil
			}
			fmt.Print(body)
			return nil
		},
	}
	cmd.Flags().StringVar(&collections, "collections", auditDefaultList, "comma-separated collections")
	cmd.Flags().BoolVar(&all, "all", false, "audit every collection on the server")
	cmd.Flags().IntVar(&sample, "sample", 1000, "points sampled per collection for payload/vector checks")
	cmd.Flags().StringVar(&out, "out", "", "write the inventory to a file instead of stdout")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit JSON instead of markdown")
	return cmd
}

func auditExpected() auditExpectedManifest {
	m := auditExpectedManifest{Model: auditDefaultModel, Dimensions: auditDefaultDim, Source: "defaults"}
	if v := strings.TrimSpace(os.Getenv("EMBEDDINGS_MODEL")); v != "" {
		m.Model = v
		m.Source = "EMBEDDINGS_MODEL"
	}
	if v := strings.TrimSpace(os.Getenv("EMBEDDINGS_DIM")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			m.Dimensions = n
			m.Source = "environment"
		}
	}
	return m
}

func runAudit(names []string, sample int) (*auditReport, error) {
	report := &auditReport{
		URL:         normalizeURL(qdrantURL),
		GeneratedAt: time.Now().UTC(),
		Sample:      sample,
		Expected:    auditExpected(),
	}

	for _, name := range names {
		ca := auditCollection(name, sample)
		report.Collections = append(report.Collections, ca)
	}
	return report, nil
}

func normalizeURL(u string) string {
	if !strings.HasPrefix(u, "http") {
		return "http://" + u
	}
	return u
}

var auditHTTP = &http.Client{Timeout: 60 * time.Second}

func auditRequest(method, path string, body any) ([]byte, error) {
	var reader io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, normalizeURL(qdrantURL)+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := auditHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("qdrant unreachable: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("qdrant %s %s → %d: %s", method, path, resp.StatusCode, truncate(string(data), 200))
	}
	return data, nil
}

func fetchCollectionNames() ([]string, error) {
	data, err := auditRequest(http.MethodGet, "/collections", nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Collections []struct {
				Name string `json:"name"`
			} `json:"collections"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("collections parse: %w", err)
	}
	names := make([]string, 0, len(res.Result.Collections))
	for _, c := range res.Result.Collections {
		names = append(names, c.Name)
	}
	sort.Strings(names)
	return names, nil
}

func auditCollection(name string, sample int) *collectionAudit {
	ca := &collectionAudit{
		Name:        name,
		VectorDims:  map[int]int{},
		Kinds:       map[string]int{},
		Producers:   map[string]int{},
		PayloadKeys: map[string]int{},
	}

	info, err := auditCollectionConfig(name)
	if err != nil {
		ca.Errors = append(ca.Errors, err.Error())
		return ca
	}
	ca.Status = info.Status
	ca.CreatedAt = info.CreatedAt
	ca.Points = info.Points
	ca.VectorSize = info.VectorSize
	ca.Distance = info.Distance

	if exact, err := auditCount(name); err == nil {
		ca.Points = exact
		ca.ExactCount = true
	} else {
		ca.Errors = append(ca.Errors, "exact count unavailable: "+err.Error())
	}

	points, err := auditScroll(name, sample)
	if err != nil {
		ca.Errors = append(ca.Errors, "sample unavailable: "+err.Error())
		return ca
	}
	ca.Sample = len(points)
	ca.SampledAll = ca.ExactCount && int64(len(points)) >= ca.Points

	sources := map[string]bool{}
	runs := map[string]bool{}
	// source occurrence -> actual points, expected chunk count
	chunkGroups := map[string]int{}
	chunkExpected := map[string]int{}
	labels := map[string]bool{}
	concepts := map[string]bool{}
	pairs := map[string]map[string]bool{} // source+text -> run ids
	unknown := map[string]bool{}

	for _, pt := range points {
		payload, _ := pt["payload"].(map[string]any)

		for k := range payload {
			ca.PayloadKeys[k]++
			if !auditKnownFields[k] {
				unknown[k] = true
			}
		}

		kind := payloadKind(payload)
		ca.Kinds[kind]++

		if model := recordedProducer(payload); model != "" {
			ca.Producers[model]++
		} else {
			ca.Unrecorded++
		}

		auditVector(ca, pt["vector"])

		switch kind {
		case "chunk":
			text := stringField(payload, "text")
			src := stringField(payload, "source")
			if text == "" {
				ca.MissingText++
			}
			if src == "" {
				ca.MissingSource++
			} else {
				sources[src] = true
			}
			if stringField(payload, "run_id") == "" {
				ca.MissingRunID++
			}
			rid := stringField(payload, "run_id")
			if stringField(payload, "source_id") == "" {
				ca.MissingSourceID++
			}
			evidenceID := stringField(payload, "evidence_id")
			if evidenceID == "" {
				ca.MissingEvidenceID++
			}
			if src != "" && text != "" {
				key := evidenceID
				if key != "" {
					key = "ev:" + key
				} else {
					// Old records have no stable evidence identity; fall back to
					// source+text and report that identity is missing.
					key = "src:" + src + "\x00" + text
				}
				seenIn, ok := pairs[key]
				if !ok {
					pairs[key] = map[string]bool{rid: true}
				} else {
					ca.DuplicatePairs++
					if seenIn[rid] {
						ca.DuplicateSameRun++
					} else {
						ca.DuplicateCrossRun++
					}
					seenIn[rid] = true
				}
			}
			if boolField(payload, "lens_correction") {
				ca.LensCorrections++
			}
			if rid != "" {
				runs[rid] = true
			}
			sid := stringField(payload, "source_id")
			chCount := intField(payload, "chunk_count")
			if sid != "" && chCount > 0 {
				key := sid + "|" + rid
				chunkGroups[key]++
				if chCount > chunkExpected[key] {
					chunkExpected[key] = chCount
				}
			}
		case "node":
			if label := stringField(payload, "label"); label != "" {
				labels[label] = true
			}
			if rid := stringField(payload, "run_id"); rid != "" {
				runs[rid] = true
			}
		case "meta":
			if c := stringField(payload, "concept"); c != "" {
				concepts[c] = true
			}
			if boolField(payload, "is_attractor") {
				ca.Attractors++
			}
		}
	}

	ca.UniqueSources = len(sources)
	ca.UniqueRuns = len(runs)
	ca.UniqueLabels = len(labels)
	ca.UniqueConcepts = len(concepts)
	ca.ChunkCountSources = len(chunkGroups)
	for key, actual := range chunkGroups {
		if expected := chunkExpected[key]; expected > 0 && actual != expected {
			ca.ChunkCountMismatch++
		}
	}
	ca.UnknownKeys = sortedKeys(unknown)
	return ca
}

type auditCollectionInfo struct {
	Status     string
	CreatedAt  string
	Points     int64
	VectorSize int
	Distance   string
}

func auditCollectionConfig(name string) (*auditCollectionInfo, error) {
	data, err := auditRequest(http.MethodGet, "/collections/"+name, nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Status      string `json:"status"`
			PointsCount int64  `json:"points_count"`
			CreatedAt   string `json:"created_at"`
			Config      struct {
				Params struct {
					Vectors json.RawMessage `json:"vectors"`
				} `json:"params"`
			} `json:"config"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("collection config parse: %w", err)
	}

	info := &auditCollectionInfo{
		Status:    res.Result.Status,
		CreatedAt: res.Result.CreatedAt,
		Points:    res.Result.PointsCount,
	}

	// Unnamed vector config.
	var single struct {
		Size     int    `json:"size"`
		Distance string `json:"distance"`
	}
	if err := json.Unmarshal(res.Result.Config.Params.Vectors, &single); err == nil && single.Size > 0 {
		info.VectorSize = single.Size
		info.Distance = single.Distance
		return info, nil
	}
	// Named vectors: report the first deterministically.
	var named map[string]struct {
		Size     int    `json:"size"`
		Distance string `json:"distance"`
	}
	if err := json.Unmarshal(res.Result.Config.Params.Vectors, &named); err != nil {
		return info, nil // unknown shape; leave size 0 and let the report say so
	}
	names := make([]string, 0, len(named))
	for n := range named {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) > 0 {
		info.VectorSize = named[names[0]].Size
		info.Distance = named[names[0]].Distance
	}
	return info, nil
}

func auditCount(name string) (int64, error) {
	data, err := auditRequest(http.MethodPost, "/collections/"+name+"/points/count",
		map[string]any{"exact": true})
	if err != nil {
		return 0, err
	}
	var res struct {
		Result struct {
			Count int64 `json:"count"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return 0, err
	}
	return res.Result.Count, nil
}

func auditScroll(name string, limit int) ([]map[string]any, error) {
	data, err := auditRequest(http.MethodPost, "/collections/"+name+"/points/scroll",
		map[string]any{"limit": limit, "with_payload": true, "with_vector": true})
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Points []map[string]any `json:"points"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res.Result.Points, nil
}

func auditVector(ca *collectionAudit, raw any) {
	var values []any
	switch v := raw.(type) {
	case []any:
		values = v
	case map[string]any:
		// Named vectors: take the first deterministically.
		names := make([]string, 0, len(v))
		for n := range v {
			names = append(names, n)
		}
		sort.Strings(names)
		if len(names) > 0 {
			values, _ = v[names[0]].([]any)
		}
	default:
		ca.VectorAbsent++
		return
	}
	if len(values) == 0 {
		ca.VectorAbsent++
		return
	}
	ca.VectorDims[len(values)]++

	nonZero := false
	for _, x := range values {
		f, ok := x.(float64)
		if !ok {
			continue
		}
		if f != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		ca.VectorZero++
	}
}

func payloadKind(payload map[string]any) string {
	switch {
	case payload["text"] != nil:
		return "chunk"
	case payload["label"] != nil:
		return "node"
	case payload["concept"] != nil:
		return "meta"
	}
	return "unknown"
}

func recordedProducer(payload map[string]any) string {
	if v := stringField(payload, "embedding_model"); v != "" {
		return v
	}
	return stringField(payload, "producer")
}

func stringField(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func boolField(m map[string]any, k string) bool {
	b, _ := m[k].(bool)
	return b
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func renderAuditMarkdown(r *auditReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Qdrant inventory (`%s`)\n\n", r.URL)
	fmt.Fprintf(&b, "- Generated: %s\n", r.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "- Read-only audit: no writes, repairs or migrations were performed.\n")
	fmt.Fprintf(&b, "- Sampling: up to %d points per collection. Metrics marked `sample` cover only the sampled points; counts outside the sample are unknown.\n", r.Sample)
	fmt.Fprintf(&b, "- Expected KAE space: `%s` (%d dims), Cosine — from %s.\n\n", r.Expected.Model, r.Expected.Dimensions, r.Expected.Source)

	for _, c := range r.Collections {
		fmt.Fprintf(&b, "## `%s`\n\n", c.Name)
		if len(c.Errors) > 0 {
			for _, e := range c.Errors {
				fmt.Fprintf(&b, "- **error:** %s\n", e)
			}
			b.WriteString("\n")
		}

		coverage := "unknown"
		if c.ExactCount {
			coverage = fmt.Sprintf("%d sampled of %d", c.Sample, c.Points)
			if c.SampledAll {
				coverage += " (all)"
			}
		}
		fmt.Fprintf(&b, "| Item | Observed |\n|---|---|\n")
		fmt.Fprintf(&b, "| Status | %s |\n", orUnknown(c.Status))
		fmt.Fprintf(&b, "| Created | %s |\n", orUnknown(c.CreatedAt))
		fmt.Fprintf(&b, "| Points | %d |\n", c.Points)
		fmt.Fprintf(&b, "| Coverage | %s |\n", coverage)
		fmt.Fprintf(&b, "| Vector size | %s |\n", sizeNote(c.VectorSize, r.Expected.Dimensions))
		fmt.Fprintf(&b, "| Distance | %s |\n", orUnknown(c.Distance))

		fmt.Fprintf(&b, "| Sample vector dims | %s |\n", dimsNote(c.VectorDims))
		fmt.Fprintf(&b, "| Missing vectors | %d |\n", c.VectorAbsent)
		fmt.Fprintf(&b, "| All-zero vectors | %d |\n", c.VectorZero)
		fmt.Fprintf(&b, "| Point kinds | %s |\n", mapNote(c.Kinds))
		fmt.Fprintf(&b, "| Recorded producer | %s |\n", producerNote(c.Producers, c.Unrecorded))

		if c.Kinds["chunk"] > 0 {
			fmt.Fprintf(&b, "| Unique sources | %d |\n", c.UniqueSources)
			fmt.Fprintf(&b, "| Duplicate passages (evidence_id) | %d (%d same-run, %d cross-run) |\n",
				c.DuplicatePairs, c.DuplicateSameRun, c.DuplicateCrossRun)
			fmt.Fprintf(&b, "| Points without evidence_id | %d |\n", c.MissingEvidenceID)
			fmt.Fprintf(&b, "| Points without source_id | %d |\n", c.MissingSourceID)
			if c.ChunkCountSources > 0 {
				fmt.Fprintf(&b, "| Sources with chunk-count mismatch | %d of %d |\n",
					c.ChunkCountMismatch, c.ChunkCountSources)
			}
			fmt.Fprintf(&b, "| Missing source | %d |\n", c.MissingSource)
			fmt.Fprintf(&b, "| Missing text | %d |\n", c.MissingText)
			fmt.Fprintf(&b, "| Missing run_id | %d |\n", c.MissingRunID)
			fmt.Fprintf(&b, "| Lens corrections | %d |\n", c.LensCorrections)
		}
		if c.Kinds["node"] > 0 {
			fmt.Fprintf(&b, "| Unique labels | %d |\n", c.UniqueLabels)
			fmt.Fprintf(&b, "| Unique runs | %d |\n", c.UniqueRuns)
		}
		if c.Kinds["meta"] > 0 {
			fmt.Fprintf(&b, "| Unique concepts | %d |\n", c.UniqueConcepts)
			fmt.Fprintf(&b, "| Attractors (sampled) | %d |\n", c.Attractors)
		}
		b.WriteString("\n")

		if len(c.UnknownKeys) > 0 {
			fmt.Fprintf(&b, "- Unknown payload keys: %s\n", "`"+strings.Join(c.UnknownKeys, "`, `")+"`")
		} else {
			fmt.Fprintf(&b, "- Unknown payload keys: none in the sample\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## Limits\n\n")
	b.WriteString("- Producer model is reported only when recorded in the payload. Points written before the manifest was added have no recorded model; this audit does not guess one.\n")
	b.WriteString("- Source versions are recorded only when the extractor knows one. Most sources expose no revision, so those points carry no `source_version` and revisions cannot be distinguished (issue #12).\n")
	b.WriteString("- Provenance joins: new nodes/edges record `evidence_ids` (stored point IDs). Older nodes have none, so historical joins still rely on `source` and `run_id` (issue #12).\n")
	b.WriteString("- Payload coverage, duplicates and vector checks are computed over the sample. Collections larger than the sample have unmeasured tails.\n")
	b.WriteString("- No retrieval-quality conclusion is drawn here. Cosine similarity within one space is not evidence that the corpus answers a question.\n")
	return b.String()
}

func sizeNote(actual, expected int) string {
	if actual == 0 {
		return "unknown"
	}
	if actual == expected {
		return fmt.Sprintf("%d (matches expected)", actual)
	}
	return fmt.Sprintf("%d (expected %d — mismatch)", actual, expected)
}

func dimsNote(m map[int]int) string {
	if len(m) == 0 {
		return "none observed"
	}
	parts := make([]string, 0, len(m))
	for dim, n := range m {
		parts = append(parts, fmt.Sprintf("%d×%d", dim, n))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func mapNote(m map[string]int) string {
	if len(m) == 0 {
		return "unknown"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s×%d", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

func producerNote(m map[string]int, unrecorded int) string {
	parts := make([]string, 0, len(m)+1)
	for k, n := range m {
		parts = append(parts, fmt.Sprintf("`%s`×%d", k, n))
	}
	sort.Strings(parts)
	if unrecorded > 0 {
		parts = append(parts, fmt.Sprintf("unrecorded×%d", unrecorded))
	}
	if len(parts) == 0 {
		return "unknown"
	}
	return strings.Join(parts, ", ")
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

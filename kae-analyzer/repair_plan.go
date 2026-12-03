package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// Model-aware repair planning (issue #13). This command is read-only: it
// inspects a collection, decides which points cannot be trusted in the target
// embedding space, and produces a plan with exact affected counts and a cost
// estimate. It never re-embeds or writes to Qdrant.

const defaultRepairPriceNote = "unknown (pass --price-per-mtok to estimate)"

type pointRecord struct {
	ID      any            `json:"id"`
	Vector  any            `json:"vector"`
	Payload map[string]any `json:"payload"`
}

type repairTarget struct {
	Model      string
	Dimensions int
	Space      string
}

type repairCategories struct {
	Match         int
	ModelMismatch int
	DimsMismatch  int
	Unrecorded    int
	MissingVector int
	ZeroVector    int
	EmptyText     int
	UnknownKind   int
}

type repairEstimate struct {
	Chars        int      `json:"chars"`
	Tokens       int      `json:"tokens"`
	CostUSD      *float64 `json:"cost_usd"`
	PricePerMTok *float64 `json:"price_per_mtok"`
}

type repairPlan struct {
	Collection         string           `json:"collection"`
	Target             repairTarget     `json:"target"`
	CollectionSize     int              `json:"collection_vector_size"`
	CollectionDist     string           `json:"collection_distance"`
	Points             int64            `json:"points"`
	Scanned            int              `json:"scanned"`
	ScanExact          bool             `json:"scan_exact"`
	Categories         repairCategories `json:"categories"`
	Selected           int              `json:"selected"`
	SelectedIDs        []string         `json:"selected_ids_sample"`
	Action             string           `json:"action"`
	RecreateRequired   bool             `json:"recreate_required"`
	CollectionMismatch bool             `json:"collection_space_mismatch"`
	Estimate           repairEstimate   `json:"estimate"`
	OriginalsExport    string           `json:"originals_export,omitempty"`
	OriginalsSHA256    string           `json:"originals_sha256,omitempty"`
	IncludeUnrecorded  bool             `json:"include_unrecorded"`
	WritesPerformed    bool             `json:"writes_performed"`
	Notes              []string         `json:"notes"`
	GeneratedAt        time.Time        `json:"generated_at"`
}

func repairPlanCmd() *cobra.Command {
	var (
		collectionName    string
		targetModel       string
		targetDims        int
		includeUnrecorded bool
		sample            int
		pricePerMTok      float64
		dumpOriginals     string
		out               string
		asJSON            bool
	)
	cmd := &cobra.Command{
		Use:   "repair-plan",
		Short: "Plan a model-aware re-embed without writing anything",
		Long: `Inspect a collection and produce a dry-run repair plan.

Points are selected only when their recorded embedding space differs from the
target, or when the vector is missing/zero. Points with no recorded producer are
NOT selected by default: their space cannot be proven. If the collection's
vector size differs from the target, in-place re-embedding is impossible and the
plan says the collection must be recreated.

The command never writes to Qdrant. --dump-originals exports the exact points a
repair would touch, with a SHA-256, so a future apply has rollback material.`,
		Example: `  kae-analyzer repair-plan --collection kae_chunks
  kae-analyzer repair-plan --collection kae_chunks --include-unrecorded --price-per-mtok 0.02
  kae-analyzer repair-plan --collection kae_chunks --dump-originals /tmp/rollback`,
		RunE: func(cmd *cobra.Command, args []string) error {
			target := repairTarget{
				Model:      targetModel,
				Dimensions: targetDims,
			}
			if target.Model == "" {
				target.Model = auditExpected().Model
			}
			if target.Dimensions <= 0 {
				target.Dimensions = auditExpected().Dimensions
			}
			target.Space = fmt.Sprintf("%s:%d:Cosine:v1", target.Model, target.Dimensions)

			var price *float64
			if pricePerMTok > 0 {
				price = &pricePerMTok
			}

			plan, err := buildRepairPlan(collectionName, target, includeUnrecorded, sample, price)
			if err != nil {
				return err
			}

			if dumpOriginals != "" && !plan.ScanExact {
				return fmt.Errorf("--dump-originals needs an exact scan; remove --sample or set it to 0")
			}
			if dumpOriginals != "" {
				path, sum, err := dumpOriginalPoints(collectionName, plan, dumpOriginals)
				if err != nil {
					return err
				}
				plan.OriginalsExport = path
				plan.OriginalsSHA256 = sum
			}

			var body string
			if asJSON {
				b, err := json.MarshalIndent(plan, "", "  ")
				if err != nil {
					return err
				}
				body = string(b) + "\n"
			} else {
				body = renderRepairPlan(plan)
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
	cmd.Flags().StringVar(&collectionName, "collection", "kae_chunks", "collection to plan")
	cmd.Flags().StringVar(&targetModel, "target-model", "", "target embedding model (default: configured)")
	cmd.Flags().IntVar(&targetDims, "target-dims", 0, "target vector size (default: configured)")
	cmd.Flags().BoolVar(&includeUnrecorded, "include-unrecorded", false,
		"also select points with no recorded producer (their space is unproven)")
	cmd.Flags().IntVar(&sample, "sample", 0, "scan at most N points (0 = all; sampling makes counts approximate)")
	cmd.Flags().Float64Var(&pricePerMTok, "price-per-mtok", 0, "USD per 1M input tokens, for a cost estimate")
	cmd.Flags().StringVar(&dumpOriginals, "dump-originals", "", "export affected points (payload+vector) to this directory")
	cmd.Flags().StringVar(&out, "out", "", "write the plan to a file instead of stdout")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit JSON instead of markdown")
	return cmd
}

func buildRepairPlan(name string, target repairTarget, includeUnrecorded bool, sample int, price *float64) (*repairPlan, error) {
	plan := &repairPlan{
		Collection:        name,
		Target:            target,
		IncludeUnrecorded: includeUnrecorded,
		WritesPerformed:   false,
		GeneratedAt:       time.Now().UTC(),
	}

	info, err := auditCollectionConfig(name)
	if err != nil {
		return nil, err
	}
	plan.CollectionSize = info.VectorSize
	plan.CollectionDist = info.Distance
	plan.Points = info.Points
	plan.CollectionMismatch = info.VectorSize != target.Dimensions ||
		!strings.EqualFold(info.Distance, "Cosine")

	if plan.CollectionMismatch {
		// Qdrant cannot change a vector's size in place. Re-embedding into this
		// collection is not a repair option, so no points are selected.
		plan.RecreateRequired = true
		plan.Action = "recreate_collection"
		plan.Notes = append(plan.Notes,
			fmt.Sprintf("collection size is %d (target %d) or distance is %q: Qdrant cannot change a vector space in place",
				info.VectorSize, target.Dimensions, info.Distance),
			"no points selected; recreate the collection and re-ingest rather than re-embedding in place")
		plan.Estimate = estimateRepair(nil, price)
		return plan, nil
	}

	points, exact, err := scanAllPoints(name, sample)
	if err != nil {
		return nil, err
	}
	plan.Scanned = len(points)
	plan.ScanExact = exact
	if !exact {
		plan.Notes = append(plan.Notes, fmt.Sprintf(
			"sampled %d points; affected counts and costs are estimates, not exact", len(points)))
	}

	var selected []pointRecord
	ids := []string{}
	for _, p := range points {
		cat, selectIt, _ := classifyPoint(p, target, includeUnrecorded)
		switch cat {
		case "match":
			plan.Categories.Match++
		case "model_mismatch":
			plan.Categories.ModelMismatch++
		case "dims_mismatch":
			plan.Categories.DimsMismatch++
		case "unrecorded":
			plan.Categories.Unrecorded++
		case "missing_vector":
			plan.Categories.MissingVector++
		case "zero_vector":
			plan.Categories.ZeroVector++
		case "empty_text":
			plan.Categories.EmptyText++
		default:
			plan.Categories.UnknownKind++
		}
		if !selectIt {
			continue
		}
		selected = append(selected, p)
		if len(ids) < 20 {
			ids = append(ids, formatPointID(p.ID))
		}
	}

	plan.Selected = len(selected)
	plan.SelectedIDs = ids
	plan.Estimate = estimateRepair(selected, price)

	switch {
	case plan.Selected == 0:
		plan.Action = "none"
	default:
		plan.Action = "reembed_selected"
	}
	if plan.Categories.Unrecorded > 0 && !includeUnrecorded {
		plan.Notes = append(plan.Notes,
			fmt.Sprintf("%d point(s) have no recorded producer; they are not selected because their space cannot be proven (use --include-unrecorded to include them)",
				plan.Categories.Unrecorded))
	}
	if plan.Categories.EmptyText > 0 {
		plan.Notes = append(plan.Notes,
			fmt.Sprintf("%d point(s) have empty text and cannot be re-embedded", plan.Categories.EmptyText))
	}
	plan.Notes = append(plan.Notes,
		"read-only: no vectors, payloads or collections were changed")
	return plan, nil
}

// classifyPoint decides a point's category and whether a repair should target
// it. Empty text is never selected: there is nothing to embed.
func classifyPoint(p pointRecord, target repairTarget, includeUnrecorded bool) (category string, selected bool, chars int) {
	if payloadKind(p.Payload) != "chunk" {
		return "unknown_kind", false, 0
	}
	text := stringField(p.Payload, "text")
	if strings.TrimSpace(text) == "" {
		return "empty_text", false, 0
	}

	if vectorAbsent(p.Vector) {
		return "missing_vector", true, len(text)
	}
	if vectorAllZero(p.Vector) {
		return "zero_vector", true, len(text)
	}

	model := stringField(p.Payload, "embedding_model")
	dims := intField(p.Payload, "embedding_dims")
	switch {
	case model == "" && dims == 0:
		return "unrecorded", includeUnrecorded, len(text)
	case model != "" && model != target.Model:
		return "model_mismatch", true, len(text)
	case dims != 0 && dims != target.Dimensions:
		return "dims_mismatch", true, len(text)
	}
	return "match", false, 0
}

func estimateRepair(points []pointRecord, price *float64) repairEstimate {
	chars := 0
	for _, p := range points {
		chars += len(stringField(p.Payload, "text"))
	}
	tokens := int(math.Ceil(float64(chars) / 4.0))
	est := repairEstimate{Chars: chars, Tokens: tokens, PricePerMTok: price}
	if price != nil {
		cost := float64(tokens) / 1e6 * *price
		est.CostUSD = &cost
	}
	return est
}

func scanAllPoints(name string, sample int) ([]pointRecord, bool, error) {
	limit := 256
	all := make([]pointRecord, 0, limit)
	var offset any
	for page := 0; page < 100000; page++ {
		body := map[string]any{
			"limit":        limit,
			"with_payload": true,
			"with_vector":  true,
		}
		if offset != nil {
			body["offset"] = offset
		}
		data, err := auditRequest(http.MethodPost, "/collections/"+name+"/points/scroll", body)
		if err != nil {
			return nil, false, err
		}
		var res struct {
			Result struct {
				Points         []pointRecord `json:"points"`
				NextPageOffset any           `json:"next_page_offset"`
			} `json:"result"`
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&res); err != nil {
			return nil, false, fmt.Errorf("scroll parse: %w", err)
		}
		all = append(all, res.Result.Points...)
		if sample > 0 && len(all) >= sample {
			return all[:sample], false, nil
		}
		if res.Result.NextPageOffset == nil || len(res.Result.Points) == 0 {
			return all, true, nil
		}
		offset = res.Result.NextPageOffset
	}
	return nil, false, fmt.Errorf("scroll %s: too many pages", name)
}

// dumpOriginalPoints writes the exact points a repair would touch. The file is
// the rollback material: upserting these records restores the previous vectors
// and payloads.
func dumpOriginalPoints(name string, plan *repairPlan, dir string) (string, string, error) {
	if plan.Selected == 0 {
		return "", "", nil
	}
	points, _, err := scanAllPoints(name, 0)
	if err != nil {
		return "", "", err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	path := filepath.Join(dir, name+"_repair_originals.jsonl")
	f, err := os.Create(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()

	written := 0
	for _, p := range points {
		if !repairSelects(p, plan.Target, plan.IncludeUnrecorded) {
			continue
		}
		line, err := json.Marshal(p)
		if err != nil {
			return "", "", err
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			return "", "", err
		}
		written++
	}
	if written != plan.Selected {
		_ = os.Remove(path)
		return "", "", fmt.Errorf("originals export wrote %d points but the plan selected %d; removed the mismatched rollback file",
			written, plan.Selected)
	}
	if err := f.Sync(); err != nil {
		return "", "", err
	}

	sum, err := fileSHA256(path)
	if err != nil {
		return "", "", err
	}
	return path, sum, nil
}

func repairSelects(p pointRecord, target repairTarget, includeUnrecorded bool) bool {
	_, selected, _ := classifyPoint(p, target, includeUnrecorded)
	return selected
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := bufio.NewReader(f).WriteTo(h); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func renderRepairPlan(p *repairPlan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Repair plan for `%s`\n\n", p.Collection)
	fmt.Fprintf(&b, "- Generated: %s\n", p.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "- Target space: `%s`\n", p.Target.Space)
	fmt.Fprintf(&b, "- Collection: %d-dim, %s, %d points\n", p.CollectionSize, orUnknown(p.CollectionDist), p.Points)
	fmt.Fprintf(&b, "- Scan: %d points (%s)\n", p.Scanned, map[bool]string{true: "all", false: "sampled"}[p.ScanExact])
	fmt.Fprintf(&b, "- **Writes performed: none**\n\n")

	fmt.Fprintf(&b, "| Category | Points |\n|---|---|\n")
	fmt.Fprintf(&b, "| Matches target | %d |\n", p.Categories.Match)
	fmt.Fprintf(&b, "| Model mismatch | %d |\n", p.Categories.ModelMismatch)
	fmt.Fprintf(&b, "| Dimension mismatch | %d |\n", p.Categories.DimsMismatch)
	fmt.Fprintf(&b, "| No recorded producer | %d |\n", p.Categories.Unrecorded)
	fmt.Fprintf(&b, "| Missing vector | %d |\n", p.Categories.MissingVector)
	fmt.Fprintf(&b, "| All-zero vector | %d |\n", p.Categories.ZeroVector)
	fmt.Fprintf(&b, "| Empty text (unrepairable) | %d |\n", p.Categories.EmptyText)
	if p.Categories.UnknownKind > 0 {
		fmt.Fprintf(&b, "| Non-chunk points | %d |\n", p.Categories.UnknownKind)
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "**Selected for repair: %d points** (action: `%s`)\n\n", p.Selected, p.Action)
	if p.Selected > 0 && len(p.SelectedIDs) > 0 {
		fmt.Fprintf(&b, "- Sample IDs: `%s`\n", strings.Join(p.SelectedIDs, "`, `"))
	}
	fmt.Fprintf(&b, "- Input size: %d chars ≈ %d tokens\n", p.Estimate.Chars, p.Estimate.Tokens)
	if p.Estimate.CostUSD != nil {
		fmt.Fprintf(&b, "- Estimated cost: $%.4f at $%.4f / 1M tokens\n", *p.Estimate.CostUSD, *p.Estimate.PricePerMTok)
	} else {
		fmt.Fprintf(&b, "- Estimated cost: %s\n", defaultRepairPriceNote)
	}
	if p.RecreateRequired {
		fmt.Fprintf(&b, "- **Collection must be recreated**: %d-dim does not match the %d-dim target. In-place re-embedding is impossible.\n",
			p.CollectionSize, p.Target.Dimensions)
	}
	if p.OriginalsExport != "" {
		fmt.Fprintf(&b, "- Originals exported: `%s` (sha256 `%s`)\n", p.OriginalsExport, p.OriginalsSHA256)
		fmt.Fprintf(&b, "- Rollback: upsert those records back into the collection; they contain the previous payload and vector.\n")
	}
	b.WriteString("\n")
	for _, n := range p.Notes {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	return b.String()
}

func formatPointID(v any) string {
	switch id := v.(type) {
	case json.Number:
		return id.String()
	case float64:
		return fmt.Sprintf("%.0f", id)
	case string:
		return id
	}
	return fmt.Sprintf("%v", v)
}

func intField(m map[string]any, k string) int {
	switch v := m[k].(type) {
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case int:
		return v
	}
	return 0
}

func vectorAbsent(raw any) bool {
	switch v := raw.(type) {
	case nil:
		return true
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}

func vectorAllZero(raw any) bool {
	var values []any
	switch v := raw.(type) {
	case []any:
		values = v
	case map[string]any:
		names := make([]string, 0, len(v))
		for n := range v {
			names = append(names, n)
		}
		sort.Strings(names)
		if len(names) > 0 {
			values, _ = v[names[0]].([]any)
		}
	}
	if len(values) == 0 {
		return false
	}
	for _, x := range values {
		if f, ok := x.(float64); ok && f != 0 {
			return false
		}
		if n, ok := x.(json.Number); ok {
			if f, err := n.Float64(); err == nil && f != 0 {
				return false
			}
		}
	}
	return true
}

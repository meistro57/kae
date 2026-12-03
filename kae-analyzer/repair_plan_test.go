package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- repair plan ---

func repairFixture(t *testing.T, vectorSize int, points []map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/collections/"):
			_, _ = fmt.Fprintf(w, `{"result":{"status":"green","points_count":%d,
				"config":{"params":{"vectors":{"size":%d,"distance":"Cosine"}}}}}`, len(points), vectorSize)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/points/scroll"):
			body, _ := json.Marshal(map[string]any{
				"result": map[string]any{"points": points, "next_page_offset": nil},
			})
			_, _ = w.Write(body)
		default:
			t.Errorf("repair-plan issued an unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)

	old := qdrantURL
	qdrantURL = srv.URL
	t.Cleanup(func() { qdrantURL = old })
	return srv
}

func chunkPoint(id int, text, model string, dims int, vector []any) map[string]any {
	payload := map[string]any{"text": text, "source": "s", "run_id": "r1"}
	if model != "" {
		payload["embedding_model"] = model
	}
	if dims != 0 {
		payload["embedding_dims"] = dims
	}
	return map[string]any{"id": id, "vector": vector, "payload": payload}
}

func nonzeroVec(n int) []any {
	v := make([]any, n)
	v[0] = 1.0
	return v
}

func repairPoints() []map[string]any {
	const size = 4
	return []map[string]any{
		chunkPoint(1, "matching text", "target/model", size, nonzeroVec(size)),
		chunkPoint(2, "different model text", "other/model", size, nonzeroVec(size)),
		chunkPoint(3, "different dims text", "target/model", 8, nonzeroVec(size)),
		chunkPoint(4, "unrecorded text", "", 0, nonzeroVec(size)),
		chunkPoint(5, "zero vector text", "target/model", size, make([]any, size)),
		{"id": 6, "vector": nonzeroVec(size), "payload": map[string]any{"text": "  ", "source": "s"}},
		{"id": 7, "vector": nonzeroVec(size), "payload": map[string]any{"label": "node"}},
	}
}

func TestRepairPlanSelectsOnlyProvenMismatches(t *testing.T) {
	repairFixture(t, 4, repairPoints())
	price := 0.02

	plan, err := buildRepairPlan("kae_chunks", repairTarget{
		Model: "target/model", Dimensions: 4, Space: "target/model:4:Cosine:v1",
	}, false, 0, &price)
	if err != nil {
		t.Fatalf("buildRepairPlan: %v", err)
	}

	if plan.Categories.Match != 1 || plan.Categories.ModelMismatch != 1 ||
		plan.Categories.DimsMismatch != 1 || plan.Categories.Unrecorded != 1 ||
		plan.Categories.ZeroVector != 1 || plan.Categories.EmptyText != 1 ||
		plan.Categories.UnknownKind != 1 {
		t.Fatalf("categories: %+v", plan.Categories)
	}
	// model mismatch + dims mismatch + zero vector. Unrecorded is not selected.
	if plan.Selected != 3 {
		t.Fatalf("selected = %d, want 3", plan.Selected)
	}
	if plan.ScanExact != true {
		t.Fatal("full scan must be reported as exact")
	}
	if plan.Estimate.CostUSD == nil {
		t.Fatal("cost should be estimated when a price is given")
	}
	if plan.Estimate.Tokens <= 0 || plan.Estimate.Chars == 0 {
		t.Fatalf("estimate: %+v", plan.Estimate)
	}
	if plan.WritesPerformed {
		t.Fatal("repair-plan must not write")
	}
	for _, n := range plan.Notes {
		if strings.Contains(n, "no recorded producer") {
			return
		}
	}
	t.Fatal("plan should explain why unrecorded points were skipped")
}

func TestRepairPlanIncludesUnrecordedWhenAsked(t *testing.T) {
	repairFixture(t, 4, repairPoints())

	plan, err := buildRepairPlan("kae_chunks", repairTarget{
		Model: "target/model", Dimensions: 4,
	}, true, 0, nil)
	if err != nil {
		t.Fatalf("buildRepairPlan: %v", err)
	}
	if plan.Selected != 4 {
		t.Fatalf("selected = %d, want 4 with unrecorded included", plan.Selected)
	}
	if plan.Estimate.CostUSD != nil {
		t.Fatal("cost must be reported as unknown without a price")
	}
}

func TestRepairPlanRefusesInPlaceRepairForWrongCollectionSize(t *testing.T) {
	repairFixture(t, 1536, repairPoints())

	plan, err := buildRepairPlan("kae_chunks", repairTarget{
		Model: "target/model", Dimensions: 3072, Space: "target/model:3072:Cosine:v1",
	}, true, 0, nil)
	if err != nil {
		t.Fatalf("buildRepairPlan: %v", err)
	}
	if !plan.RecreateRequired {
		t.Fatal("a size mismatch must require recreation")
	}
	if plan.Action != "recreate_collection" {
		t.Fatalf("action = %q", plan.Action)
	}
	if plan.Selected != 0 {
		t.Fatalf("selected = %d, want 0 (in-place re-embed is impossible)", plan.Selected)
	}
}

func TestRepairPlanSamplesAndSaysSo(t *testing.T) {
	repairFixture(t, 4, repairPoints())

	plan, err := buildRepairPlan("kae_chunks", repairTarget{
		Model: "target/model", Dimensions: 4,
	}, false, 3, nil)
	if err != nil {
		t.Fatalf("buildRepairPlan: %v", err)
	}
	if plan.ScanExact {
		t.Fatal("a sampled scan must not be reported as exact")
	}
	if plan.Scanned != 3 {
		t.Fatalf("scanned = %d, want 3", plan.Scanned)
	}
}

func TestDumpOriginalsWritesRollbackFile(t *testing.T) {
	repairFixture(t, 4, repairPoints())
	dir := t.TempDir()

	plan, err := buildRepairPlan("kae_chunks", repairTarget{
		Model: "target/model", Dimensions: 4, Space: "target/model:4:Cosine:v1",
	}, false, 0, nil)
	if err != nil {
		t.Fatalf("buildRepairPlan: %v", err)
	}
	path, sum, err := dumpOriginalPoints("kae_chunks", plan, dir)
	if err != nil {
		t.Fatalf("dumpOriginalPoints: %v", err)
	}

	if filepath.Dir(path) != dir {
		t.Fatalf("dump path = %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read dump: %v", err)
	}
	lines := strings.Count(strings.TrimSpace(string(raw)), "\n") + 1
	if lines != plan.Selected {
		t.Fatalf("dump has %d lines, plan selected %d", lines, plan.Selected)
	}
	if len(sum) != 64 {
		t.Fatalf("sha256 = %q", sum)
	}
}

func TestRepairPlanUnknownCostIsExplicit(t *testing.T) {
	repairFixture(t, 4, repairPoints())
	plan, err := buildRepairPlan("kae_chunks", repairTarget{Model: "target/model", Dimensions: 4}, false, 0, nil)
	if err != nil {
		t.Fatalf("buildRepairPlan: %v", err)
	}
	md := renderRepairPlan(plan)
	if !strings.Contains(md, "Estimated cost: unknown") {
		t.Fatalf("markdown must state unknown cost:\n%s", md)
	}
	if !strings.Contains(md, "Writes performed: none") {
		t.Fatalf("markdown must state no writes:\n%s", md)
	}
}

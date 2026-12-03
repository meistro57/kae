package metagraph

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/meistro57/kae/internal/store"
)

// Regression test for the live audit finding: every meta-graph point lacked a
// recorded embedding producer. The primary node already carried a manifest and
// evidence, and the merge dropped both on the floor when creating the meta-node.
func TestMergeRunPersistsManifestAndEvidenceOnNewMetaNode(t *testing.T) {
	var upsert map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/collections/"+store.CollectionNodes+"/points/scroll"):
			_, _ = w.Write([]byte(`{"result":{"points":[{
				"id": 1,
				"vector": [1,0,0,0],
				"payload": {
					"label": "Stoicism",
					"domain": "philosophy",
					"run_id": "run_1",
					"weight": 2.5,
					"anomaly": false,
					"cycle": 1,
					"origin": "primary",
					"evidence_ids": ["ev_1"],
					"embedding_model": "google/gemini-embedding-2",
					"embedding_dims": 4,
					"embedding_space": "google/gemini-embedding-2:4:Cosine:v1"
				}
			}]}}`))
		case strings.HasSuffix(r.URL.Path, "/collections/"+store.CollectionMetaGraph+"/points/search"):
			_, _ = w.Write([]byte(`{"result":[]}`))
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/collections/"+store.CollectionMetaGraph+"/points"):
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &upsert)
			_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	merged, created, err := MergeRun(store.NewClient(srv.URL), "run_1", 3)
	if err != nil {
		t.Fatalf("MergeRun: %v", err)
	}
	if merged != 0 || created != 1 {
		t.Fatalf("merged=%d created=%d", merged, created)
	}

	payload := firstMetaPayload(t, upsert)
	if payload["embedding_model"] != "google/gemini-embedding-2" {
		t.Fatalf("embedding_model = %v", payload["embedding_model"])
	}
	if dims, _ := payload["embedding_dims"].(float64); int(dims) != 4 {
		t.Fatalf("embedding_dims = %v", payload["embedding_dims"])
	}
	if payload["embedding_space"] != "google/gemini-embedding-2:4:Cosine:v1" {
		t.Fatalf("embedding_space = %v", payload["embedding_space"])
	}
	if payload["origin"] != "derived" {
		t.Fatalf("origin = %v", payload["origin"])
	}
	ids, _ := payload["evidence_ids"].([]any)
	if len(ids) != 1 || ids[0] != "ev_1" {
		t.Fatalf("evidence_ids = %v", payload["evidence_ids"])
	}
}

// An existing meta-node whose vector is not replaced must keep its stored
// manifest. Filling a blank one from the merging node would invent provenance
// for a vector this merge did not write.
func TestMergeRunDoesNotInventManifestForExistingVector(t *testing.T) {
	var upsert map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/collections/"+store.CollectionNodes+"/points/scroll"):
			_, _ = w.Write([]byte(`{"result":{"points":[{
				"id": 1, "vector": [1,0,0,0],
				"payload": {
					"label": "Stoicism", "run_id": "run_2", "weight": 1,
					"embedding_model": "google/gemini-embedding-2",
					"embedding_dims": 4,
					"embedding_space": "google/gemini-embedding-2:4:Cosine:v1"
				}
			}]}}`))
		case strings.HasSuffix(r.URL.Path, "/collections/"+store.CollectionMetaGraph+"/points/search"):
			_, _ = w.Write([]byte(`{"result":[{
				"id": 9, "score": 0.99, "vector": [1,0,0,0],
				"payload": {"concept": "Stoicism", "occurrence_count": 1, "total_weight": 1}
			}]}`))
		case r.Method == http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &upsert)
			_, _ = w.Write([]byte(`{"result":{"status":"completed"}}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	merged, _, err := MergeRun(store.NewClient(srv.URL), "run_2", 3)
	if err != nil {
		t.Fatalf("MergeRun: %v", err)
	}
	if merged != 1 {
		t.Fatalf("merged = %d", merged)
	}

	payload := firstMetaPayload(t, upsert)
	for _, key := range []string{"embedding_model", "embedding_dims", "embedding_space"} {
		if _, ok := payload[key]; ok {
			t.Fatalf("%s was invented for an existing vector: %v", key, payload[key])
		}
	}
}

func firstMetaPayload(t *testing.T, upsert map[string]any) map[string]any {
	t.Helper()
	points, _ := upsert["points"].([]any)
	if len(points) == 0 {
		t.Fatalf("no points in upsert: %v", upsert)
	}
	pt, _ := points[0].(map[string]any)
	payload, _ := pt["payload"].(map[string]any)
	if payload == nil {
		t.Fatalf("no payload in point: %v", pt)
	}
	return payload
}

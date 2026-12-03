package graph

import "testing"

// Issue #12: nodes record whether they are primary evidence or derived
// interpretation, and edges cite the evidence behind their endpoints.

func TestUpsertNodeMergesEvidenceWithoutDuplicates(t *testing.T) {
	g := New()
	g.UpsertNode(&Node{ID: "n1", Label: "n1", Origin: "derived", EvidenceIDs: []string{"a", "b"}})
	g.UpsertNode(&Node{ID: "n1", Label: "n1", Origin: "primary", EvidenceIDs: []string{"b", "c"}})

	n := g.AllNodes()[0]
	if n.Origin != "primary" {
		t.Fatalf("origin = %q, want primary", n.Origin)
	}
	if len(n.EvidenceIDs) != 3 {
		t.Fatalf("evidence = %v, want a,b,c", n.EvidenceIDs)
	}
}

func TestPrimaryOriginIsNotDowngraded(t *testing.T) {
	g := New()
	g.UpsertNode(&Node{ID: "n1", Label: "n1", Origin: "primary", EvidenceIDs: []string{"a"}})
	g.UpsertNode(&Node{ID: "n1", Label: "n1", Origin: "derived", EvidenceIDs: []string{"b"}})
	if n := g.AllNodes()[0]; n.Origin != "primary" {
		t.Fatalf("origin = %q, want primary", n.Origin)
	}
}

func TestAddEdgeCitesEndpointEvidence(t *testing.T) {
	g := New()
	g.UpsertNode(&Node{ID: "from", Label: "from", Origin: "primary", EvidenceIDs: []string{"a", "b"}})
	g.UpsertNode(&Node{ID: "to", Label: "to", Origin: "derived", EvidenceIDs: []string{"b", "c"}})

	e := &Edge{From: "from", To: "to", Relation: "connects_to", Confidence: 0.7}
	g.AddEdge(e)

	if len(e.EvidenceIDs) != 3 {
		t.Fatalf("edge evidence = %v, want a,b,c", e.EvidenceIDs)
	}
}

func TestAddEdgeKeepsExplicitEvidence(t *testing.T) {
	g := New()
	g.UpsertNode(&Node{ID: "from", Label: "from", EvidenceIDs: []string{"a"}})
	g.UpsertNode(&Node{ID: "to", Label: "to", EvidenceIDs: []string{"b"}})

	e := &Edge{From: "from", To: "to", EvidenceIDs: []string{"explicit"}}
	g.AddEdge(e)
	if len(e.EvidenceIDs) != 1 || e.EvidenceIDs[0] != "explicit" {
		t.Fatalf("explicit evidence overwritten: %v", e.EvidenceIDs)
	}
}

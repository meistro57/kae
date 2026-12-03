package embeddings

import "testing"

func TestManifestDescribesConfiguredSpace(t *testing.T) {
	e := NewEmbedderWithConfig(Config{
		APIKey:     "k",
		Model:      "custom/embed-model",
		Dimensions: 768,
	})

	m := e.Manifest()
	if m.Model != "custom/embed-model" {
		t.Fatalf("model = %q", m.Model)
	}
	if m.Dimensions != 768 {
		t.Fatalf("dimensions = %d", m.Dimensions)
	}
	if m.Distance != "Cosine" {
		t.Fatalf("distance = %q", m.Distance)
	}
	if m.Version == "" {
		t.Fatal("manifest version must be set")
	}
	if got, want := m.String(), "custom/embed-model:768:Cosine:"+SpaceVersion; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

func TestManifestCompatibility(t *testing.T) {
	base := NewEmbedder("k").Manifest()

	if !base.Compatible(base) {
		t.Fatal("a manifest must be compatible with itself")
	}

	other := NewEmbedderWithConfig(Config{APIKey: "k", Model: "other/model"}).Manifest()
	if base.Compatible(other) {
		t.Fatal("different models must not be compatible")
	}

	prefix := NewEmbedder("k").Manifest()
	prefix.QueryPrefix = "query: "
	if base.Compatible(prefix) {
		t.Fatal("different query formatting must not be compatible")
	}
}

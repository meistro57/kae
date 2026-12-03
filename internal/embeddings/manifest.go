package embeddings

import "fmt"

// SpaceVersion identifies the embedding-space contract this client implements.
// Bump it when the model, dimensions, distance, or text formatting changes in a
// way that makes old and new vectors incomparable.
const SpaceVersion = "v1"

// Manifest is the explicit description of the vector space a client produces.
// It is stored alongside vectors so a reader can tell which model produced a
// point instead of guessing from dimensions (issue #13).
type Manifest struct {
	Provider       string
	Model          string
	Dimensions     int
	Distance       string
	QueryPrefix    string
	DocumentPrefix string
	Normalization  string
	Version        string
}

// Manifest reports the space this Embedder writes into.
func (e *Embedder) Manifest() Manifest {
	return Manifest{
		Provider:       "openai-compatible",
		Model:          e.model,
		Dimensions:     e.dim,
		Distance:       "Cosine",
		QueryPrefix:    "",
		DocumentPrefix: "",
		Normalization:  "none (cosine)",
		Version:        SpaceVersion,
	}
}

// String renders a compact identity suitable for a payload field.
func (m Manifest) String() string {
	return fmt.Sprintf("%s:%d:%s:%s", m.Model, m.Dimensions, m.Distance, m.Version)
}

// Compatible reports whether two manifests describe the same vector space.
func (m Manifest) Compatible(other Manifest) bool {
	return m.Model == other.Model &&
		m.Dimensions == other.Dimensions &&
		m.Distance == other.Distance &&
		m.QueryPrefix == other.QueryPrefix &&
		m.DocumentPrefix == other.DocumentPrefix &&
		m.Normalization == other.Normalization
}

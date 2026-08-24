package backend

import "github.com/arisu-archive/bluearchive-togo/pkg/converter/types"

// Artifact is a generated file relative to a writer output directory.
type Artifact struct {
	Path    string
	Content []byte
}

// Backend generates output artifacts from converted classes and their registry.
type Backend interface {
	Name() string
	Generate(classes []*types.ClassInfo, registry *types.Registry) ([]Artifact, error)
}

// Package generator defines target-neutral generator output.
package generator

// Artifact is a generated file relative to the configured output directory.
type Artifact struct {
	Path    string
	Content []byte
}

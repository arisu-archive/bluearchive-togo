package generator

import "github.com/arisu-archive/bluearchive-togo/pkg/converter/types"

// TypeGenerator handles generation for specific type categories
type TypeGenerator interface {
	// CanHandle checks if this generator handles the given class
	CanHandle(class *types.ClassInfo) bool

	// Generate produces the type definition (without package/imports)
	Generate(class *types.ClassInfo) (*GeneratedCode, error)
}

// GeneratedCode encapsulates the result of code generation
type GeneratedCode struct {
	Code    string
	Imports []string
}

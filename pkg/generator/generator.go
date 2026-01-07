package generator

import (
	"fmt"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// Generator handles Go code generation from ClassInfo (coordinator)
type Generator struct {
	mapper      *types.Mapper
	packageName string
	generators  []TypeGenerator
	assembler   *FileAssembler
	omitEmpty   bool
	omitZero    bool
}

// GeneratorOption is a functional option for configuring the Generator
type GeneratorOption func(*Generator)

// WithOmitEmpty configures the generator to add omitempty JSON tags
func WithOmitEmpty(omitEmpty bool) GeneratorOption {
	return func(g *Generator) {
		g.omitEmpty = omitEmpty
	}
}

// WithOmitZero configures the generator to add omitzero JSON tags
func WithOmitZero(omitZero bool) GeneratorOption {
	return func(g *Generator) {
		g.omitZero = omitZero
	}
}

// NewGenerator creates a new code generator with all type generators
func NewGenerator(mapper *types.Mapper, packageName string, opts ...GeneratorOption) *Generator {
	g := &Generator{
		mapper:      mapper,
		packageName: packageName,
		assembler:   NewFileAssembler(packageName, mapper),
	}

	for _, opt := range opts {
		opt(g)
	}

	g.generators = []TypeGenerator{
		NewEnumGenerator(mapper),
		NewKeyedCollectionGenerator(mapper),
		NewCollectionGenerator(mapper),
		NewStructGenerator(mapper, g.omitEmpty, g.omitZero), // Fallback - check last
	}

	return g
}

// GenerateFile generates a complete Go file with package, imports, and type definition
func (g *Generator) GenerateFile(class *types.ClassInfo) (string, error) {
	// Find appropriate generator
	for _, gen := range g.generators {
		if gen.CanHandle(class) {
			code, err := gen.Generate(class)
			if err != nil {
				return "", err
			}
			// If no code was generated (empty type), return empty string
			if code.Code == "" {
				return "", nil
			}
			return g.assembler.AssembleFile(code), nil
		}
	}
	return "", fmt.Errorf("no generator found for class: %s", class.Name)
}

// GenerateStruct generates Go struct code for a ClassInfo (legacy method for compatibility)
// This method is now deprecated in favor of the new generator architecture
func (g *Generator) GenerateStruct(class *types.ClassInfo) (code string, imports []string, err error) {
	gen := NewStructGenerator(g.mapper, g.omitEmpty, g.omitZero)
	if !gen.CanHandle(class) {
		return "", nil, fmt.Errorf("class %s cannot be generated as a struct", class.Name)
	}

	result, err := gen.Generate(class)
	if err != nil {
		return "", nil, err
	}

	return result.Code, result.Imports, nil
}

// GenerateMethods generates method stubs for a class
// NOTE: Methods are NOT converted - only struct definitions
func (g *Generator) GenerateMethods(class *types.ClassInfo) (code string, imports []string, err error) {
	// DO NOT convert methods - return empty
	return "", nil, nil
}

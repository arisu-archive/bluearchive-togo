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
}

// NewGenerator creates a new code generator with all type generators
func NewGenerator(mapper *types.Mapper, packageName string) *Generator {
	return &Generator{
		mapper:      mapper,
		packageName: packageName,
		generators: []TypeGenerator{
			NewEnumGenerator(mapper),
			NewKeyedCollectionGenerator(mapper),
			NewStructGenerator(mapper), // Fallback - check last
		},
		assembler: NewFileAssembler(packageName, mapper),
	}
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
			return g.assembler.AssembleFile(code), nil
		}
	}
	return "", fmt.Errorf("no generator found for class: %s", class.Name)
}

// GenerateStruct generates Go struct code for a ClassInfo (legacy method for compatibility)
// This method is now deprecated in favor of the new generator architecture
func (g *Generator) GenerateStruct(class *types.ClassInfo) (code string, imports []string, err error) {
	gen := NewStructGenerator(g.mapper)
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

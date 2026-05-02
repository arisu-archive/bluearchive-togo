package generator

import (
	"fmt"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/jsonconv"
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

// GenerateFile generates a complete Go file with package, imports, and type definition.
//
// Dispatch order for classes carrying [JsonConverter(typeof(X))]:
//  1. ClassPreProcessor — may mutate ClassInfo (e.g. inject field-level
//     converter on a specific field).
//  2. Class-level Handler — full replacement of default emission (e.g.
//     KillLogCollection map alias).
//  3. Default TypeGenerator dispatch (Enum/KeyedCollection/Collection/Struct).
//  4. ClassPostProcessor — appends supplementary code/imports to the same
//     file (e.g. polymorphic wrapper next to a base struct).
func (g *Generator) GenerateFile(class *types.ClassInfo) (string, error) {
	if class.JsonConverter != "" {
		if pp, ok := jsonconv.LookupClassPreProcessor(class.JsonConverter); ok {
			if err := pp.PreProcess(class, g.mapper.Registry()); err != nil {
				return "", fmt.Errorf("pre-processor %s: %w", pp.Name(), err)
			}
		}

		if h, ok := jsonconv.Lookup(class.JsonConverter); ok {
			res, err := h.Emit(class)
			if err != nil {
				return "", err
			}
			if res.Code == "" {
				return "", nil
			}
			return g.assembler.AssembleFile(&GeneratedCode{
				Code:    res.Code,
				Imports: res.Imports,
			}), nil
		}
	}

	for _, gen := range g.generators {
		if !gen.CanHandle(class) {
			continue
		}
		code, err := gen.Generate(class)
		if err != nil {
			return "", err
		}
		if code.Code == "" {
			return "", nil
		}
		if class.JsonConverter != "" {
			if pp, ok := jsonconv.LookupClassPostProcessor(class.JsonConverter); ok {
				extra, err := pp.PostProcess(class, g.mapper.Registry())
				if err != nil {
					return "", fmt.Errorf("post-processor %s: %w", pp.Name(), err)
				}
				if extra.Code != "" {
					code.Code += extra.Code
					code.Imports = append(code.Imports, extra.Imports...)
				}
			}
		}
		return g.assembler.AssembleFile(code), nil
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

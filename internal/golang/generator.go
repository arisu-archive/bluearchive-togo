// Package golang generates deterministic Go JSON models and strongly-typed
// Go MemoryPack DAOs from normalized schemas.
package golang

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/artifact"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

// Config controls Go source generation.
type Config struct {
	PackageName       string
	NamespaceMappings map[string]string
	ImportAliases     map[string]string
	OmitEmpty         bool
	OmitZero          bool
}

// Generator emits Go artifacts from a normalized schema.
type Generator struct {
	config Config
}

var (
	errNilSchema    = errors.New("schema is nil")
	errEmptyPackage = errors.New("package name is empty")
)

// New creates a Go generator.
func New(config Config) *Generator {
	config.NamespaceMappings = cloneStringMap(config.NamespaceMappings)
	config.ImportAliases = cloneStringMap(config.ImportAliases)
	return &Generator{config: config}
}

// Name returns the output target name.
func (*Generator) Name() string { return "go" }

// Generate emits helper files and one Go file per declaration.
func (g *Generator) Generate(s *schema.Schema) ([]artifact.Artifact, error) {
	if s == nil {
		return nil, fmt.Errorf("generate Go models: %w", errNilSchema)
	}
	if strings.TrimSpace(g.config.PackageName) == "" {
		return nil, fmt.Errorf("generate Go models: %w", errEmptyPackage)
	}

	declarations := slices.Clone(s.Declarations)
	for i, declaration := range declarations {
		if declaration == nil {
			return nil, fmt.Errorf("generate Go models: declaration at index %d is nil", i)
		}
	}
	slices.SortFunc(declarations, func(a, b *schema.Declaration) int {
		return cmp.Compare(a.QualifiedName(), b.QualifiedName())
	})

	mapper := newSchemaMapper(s, g.config.NamespaceMappings, g.config.ImportAliases)
	emitter := newSchemaEmitter(mapper, g.config.PackageName, g.config)
	artifacts := []artifact.Artifact{
		{Path: unityTypesFileName, Content: []byte(GetUnityTypesFile(g.config.PackageName))},
		{Path: "mx_types.go", Content: []byte(GetMxTypesFile(g.config.PackageName))},
	}
	for _, declaration := range declarations {
		content, err := emitter.emit(declaration)
		if err != nil {
			return nil, fmt.Errorf("generate %s: %w", declaration.QualifiedName(), err)
		}
		if strings.TrimSpace(content) == "" {
			continue
		}
		artifacts = append(artifacts, artifact.Artifact{
			Path:    declaration.Name + ".go",
			Content: []byte(content),
		})
	}
	return artifacts, nil
}

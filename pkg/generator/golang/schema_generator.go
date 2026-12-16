package golang

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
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

// New creates a Go generator.
func New(config Config) *Generator {
	config.NamespaceMappings = cloneStringMap(config.NamespaceMappings)
	config.ImportAliases = cloneStringMap(config.ImportAliases)
	return &Generator{config: config}
}

// Name returns the output target name.
func (*Generator) Name() string { return "go" }

// Generate emits helper files and one Go file per declaration.
func (g *Generator) Generate(schema *types.Schema) ([]generator.Artifact, error) {
	if schema == nil {
		return nil, fmt.Errorf("generate Go models: schema is nil")
	}
	if strings.TrimSpace(g.config.PackageName) == "" {
		return nil, fmt.Errorf("generate Go models: package name is empty")
	}

	declarations := append([]*types.Declaration(nil), schema.Declarations...)
	for i, declaration := range declarations {
		if declaration == nil {
			return nil, fmt.Errorf("generate Go models: declaration at index %d is nil", i)
		}
	}
	sort.Slice(declarations, func(i, j int) bool {
		return declarations[i].QualifiedName() < declarations[j].QualifiedName()
	})

	mapper := newSchemaMapper(schema, g.config.NamespaceMappings, g.config.ImportAliases)
	emitter := newSchemaEmitter(mapper, g.config.PackageName, g.config)
	artifacts := []generator.Artifact{
		{Path: "unity_types.go", Content: []byte(GetUnityTypesFile(g.config.PackageName))},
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
		artifacts = append(artifacts, generator.Artifact{
			Path:    declaration.Name + ".go",
			Content: []byte(content),
		})
	}
	return artifacts, nil
}

func describeType(expression types.TypeExpr) string {
	switch expression.Kind {
	case types.TypeNamed:
		if len(expression.Arguments) == 0 {
			return expression.Name
		}
		arguments := make([]string, len(expression.Arguments))
		for i, argument := range expression.Arguments {
			arguments[i] = describeType(argument)
		}
		return expression.Name + "<" + strings.Join(arguments, ", ") + ">"
	case types.TypeArray:
		if expression.Element != nil {
			return describeType(*expression.Element) + "[]"
		}
	case types.TypeNullable:
		if expression.Element != nil {
			return describeType(*expression.Element) + "?"
		}
	}
	return "<invalid>"
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

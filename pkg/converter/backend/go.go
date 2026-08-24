package backend

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
)

// GoConfig configures the Go backend's package and type-mapping behavior.
type GoConfig struct {
	PackageName       string
	NamespaceMappings map[string]string
	ImportAliases     map[string]string
	OmitEmpty         bool
	OmitZero          bool
}

// Go adapts the existing Go generator to the converter backend contract.
type Go struct {
	config GoConfig
}

// NewGo creates a Go backend with the supplied generation configuration.
func NewGo(config GoConfig) *Go {
	return &Go{config: config}
}

// Name returns the backend identifier used by converter orchestration.
func (g *Go) Name() string {
	return "go"
}

// Generate returns shared helper files followed by deterministically ordered class files.
func (g *Go) Generate(classes []*types.ClassInfo, registry *types.Registry) ([]Artifact, error) {
	mapper := types.NewMapper(registry, g.config.NamespaceMappings, g.config.ImportAliases)
	gen := generator.NewGenerator(
		mapper,
		g.config.PackageName,
		generator.WithOmitEmpty(g.config.OmitEmpty),
		generator.WithOmitZero(g.config.OmitZero),
	)
	artifacts := []Artifact{
		{Path: "unity_types.go", Content: []byte(generator.GetUnityTypesFile(g.config.PackageName))},
		{Path: "mx_types.go", Content: []byte(generator.GetMxTypesFile(g.config.PackageName))},
	}

	ordered := make([]*types.ClassInfo, len(classes))
	for i, class := range classes {
		ordered[i] = cloneClassInfo(class)
	}
	sort.Slice(ordered, func(i, j int) bool {
		left := ordered[i].Namespace + "." + ordered[i].Name
		right := ordered[j].Namespace + "." + ordered[j].Name
		return left < right
	})
	for _, class := range ordered {
		content, err := gen.GenerateFile(class)
		if err != nil {
			return nil, fmt.Errorf("generate %s: %w", class.Name, err)
		}
		if strings.TrimSpace(content) == "" {
			continue
		}
		artifacts = append(artifacts, Artifact{Path: class.Name + ".go", Content: []byte(content)})
	}
	return artifacts, nil
}

func cloneClassInfo(class *types.ClassInfo) *types.ClassInfo {
	if class == nil {
		return nil
	}

	clone := *class
	clone.BaseTypes = append([]string(nil), class.BaseTypes...)
	clone.Fields = make([]types.FieldInfo, len(class.Fields))
	for i, field := range class.Fields {
		clone.Fields[i] = field
		clone.Fields[i].Tags = append([]string(nil), field.Tags...)
		clone.Fields[i].Modifiers = append([]string(nil), field.Modifiers...)
		clone.Fields[i].DefaultValue = cloneStringPointer(field.DefaultValue)
		clone.Fields[i].JsonName = cloneStringPointer(field.JsonName)
	}
	clone.Properties = make([]types.PropertyInfo, len(class.Properties))
	for i, property := range class.Properties {
		clone.Properties[i] = property
		clone.Properties[i].Tags = append([]string(nil), property.Tags...)
		clone.Properties[i].Modifiers = append([]string(nil), property.Modifiers...)
		clone.Properties[i].DefaultValue = cloneStringPointer(property.DefaultValue)
		clone.Properties[i].JsonName = cloneStringPointer(property.JsonName)
	}
	clone.Methods = make([]types.MethodInfo, len(class.Methods))
	for i, method := range class.Methods {
		clone.Methods[i] = method
		clone.Methods[i].Parameters = append([]types.ParameterInfo(nil), method.Parameters...)
		clone.Methods[i].Modifiers = append([]string(nil), method.Modifiers...)
	}
	clone.EnumValues = append([]types.EnumValue(nil), class.EnumValues...)
	return &clone
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

package convert

import (
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/golang"
	"github.com/arisu-archive/bluearchive-togo/internal/python"
)

// Target identifies a supported code-generation target.
type Target string

type targetSpec struct {
	name               Target
	requiresModulePath bool
	memoryPackMode     bool
	newGenerator       func(*Converter) outputGenerator
	resolutionMappings func(*Converter) map[string]string
}

const (
	// TargetGo generates Go JSON model source code.
	TargetGo Target = "go"
	// TargetPython generates Python Pydantic model source code.
	TargetPython Target = "python"
	// TargetGoMemoryPack generates strongly-typed Go MemoryPack DAO code.
	TargetGoMemoryPack Target = "go-memorypack"
)

var targetCatalog = []targetSpec{
	{
		name:               TargetGo,
		requiresModulePath: true,
		newGenerator: func(c *Converter) outputGenerator {
			packageName := c.derivePackageName()
			c.logger.Infof("Using Go package name: %s", packageName)
			return golang.New(golang.Config{
				PackageName:       packageName,
				NamespaceMappings: c.namespaceMappings,
				ImportAliases:     c.importAliases,
				OmitEmpty:         c.omitEmpty,
				OmitZero:          c.omitZero,
			})
		},
		resolutionMappings: func(c *Converter) map[string]string { return c.namespaceMappings },
	},
	{
		name: TargetPython,
		newGenerator: func(*Converter) outputGenerator {
			return python.New()
		},
	},
	{
		name:               TargetGoMemoryPack,
		requiresModulePath: true,
		memoryPackMode:     true,
		newGenerator: func(c *Converter) outputGenerator {
			packageName := c.derivePackageName()
			c.logger.Infof("Using Go package name: %s", packageName)
			return golang.NewMemoryPack(golang.Config{
				PackageName:       packageName,
				NamespaceMappings: c.namespaceMappings,
				ImportAliases:     c.importAliases,
				OmitEmpty:         c.omitEmpty,
				OmitZero:          c.omitZero,
			})
		},
		resolutionMappings: func(c *Converter) map[string]string { return c.namespaceMappings },
	},
}

// ParseTargets normalizes and validates requested generation targets.
func ParseTargets(values []string) ([]Target, error) {
	if len(values) == 0 {
		return []Target{TargetGo}, nil
	}

	seen := make(map[Target]bool)
	result := make([]Target, 0, len(targetCatalog))
	for _, value := range values {
		for raw := range strings.SplitSeq(value, ",") {
			name := Target(strings.ToLower(strings.TrimSpace(raw)))
			if _, ok := lookupTarget(name); !ok {
				return nil, fmt.Errorf("unknown target %q", raw)
			}
			if !seen[name] {
				seen[name] = true
				result = append(result, name)
			}
		}
	}
	return result, nil
}

// SupportedTargetNames returns target names in CLI display order.
func SupportedTargetNames() []string {
	names := make([]string, len(targetCatalog))
	for i := range targetCatalog {
		names[i] = string(targetCatalog[i].name)
	}
	return names
}

// TargetRequiresModulePath reports whether a target needs a Go module path.
func TargetRequiresModulePath(target Target) bool {
	spec, ok := lookupTarget(target)
	return ok && spec.requiresModulePath
}

func lookupTarget(target Target) (*targetSpec, bool) {
	for i := range targetCatalog {
		if targetCatalog[i].name == target {
			return &targetCatalog[i], true
		}
	}
	return nil, false
}

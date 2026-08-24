package converter

import (
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"
)

// Target identifies a supported code-generation target.
type Target string

const (
	// TargetGo generates Go code.
	TargetGo Target = "go"
	// TargetPython generates Python code.
	TargetPython Target = "python"
)

// ParseTargets normalizes and validates requested generation targets.
func ParseTargets(values []string) ([]Target, error) {
	if len(values) == 0 {
		return []Target{TargetGo}, nil
	}

	seen := make(map[Target]bool)
	result := make([]Target, 0, 2)
	for _, value := range values {
		for _, raw := range strings.Split(value, ",") {
			name := Target(strings.ToLower(strings.TrimSpace(raw)))
			if name != TargetGo && name != TargetPython {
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

// Option is a functional option for configuring the Converter
type Option func(*Converter)

// WithTargets sets the requested generation targets.
func WithTargets(targets ...Target) Option {
	return func(c *Converter) {
		seen := make(map[Target]bool, len(targets))
		c.targets = make([]Target, 0, len(targets))
		for _, target := range targets {
			if seen[target] {
				continue
			}
			seen[target] = true
			c.targets = append(c.targets, target)
		}
	}
}

// WithLogger sets the logger
func WithLogger(logger *logrus.Logger) Option {
	return func(c *Converter) {
		c.logger = logger
	}
}

// WithModulePath sets the Go module path
func WithModulePath(modulePath string) Option {
	return func(c *Converter) {
		c.modulePath = modulePath
	}
}

// WithNamespaceFilter sets the namespace filter
func WithNamespaceFilter(filter string) Option {
	return func(c *Converter) {
		c.namespaceFilter = filter
	}
}

// WithNamespaceMappings sets the namespace mappings
func WithNamespaceMappings(mappings map[string]string) Option {
	return func(c *Converter) {
		c.namespaceMappings = mappings
	}
}

// WithImportAliases sets the import path aliases
func WithImportAliases(aliases map[string]string) Option {
	return func(c *Converter) {
		c.importAliases = aliases
	}
}

// WithOmitEmpty adds omitempty JSON tags to all struct fields
func WithOmitEmpty(omitEmpty bool) Option {
	return func(c *Converter) {
		c.omitEmpty = omitEmpty
	}
}

// WithOmitZero adds omitzero JSON tags to all struct fields
func WithOmitZero(omitZero bool) Option {
	return func(c *Converter) {
		c.omitZero = omitZero
	}
}

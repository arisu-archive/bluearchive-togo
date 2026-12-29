package convert

import (
	"slices"

	"github.com/sirupsen/logrus"
)

// Option is a functional option for configuring a Converter.
type Option func(*Converter)

// WithTargets sets the requested generation targets in first-seen deduplicated order.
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

// WithLogger sets the structured logger used during conversion.
func WithLogger(logger *logrus.Logger) Option {
	return func(c *Converter) {
		if logger != nil {
			c.logger = logger
		}
	}
}

// WithModulePath sets the Go module base path.
func WithModulePath(modulePath string) Option {
	return func(c *Converter) {
		c.modulePath = modulePath
	}
}

// WithNamespaceFilter sets the C# namespace filter.
func WithNamespaceFilter(filter string) Option {
	return func(c *Converter) {
		c.namespaceFilter = filter
	}
}

// WithRoots sets explicit fully-qualified C# root type names for transitive closure resolution.
func WithRoots(roots ...string) Option {
	return func(c *Converter) {
		c.roots = slices.Clone(roots)
	}
}

// WithNamespaceMappings sets C# namespace to Go import path mappings.
func WithNamespaceMappings(mappings map[string]string) Option {
	return func(c *Converter) {
		c.namespaceMappings = mappings
	}
}

// WithImportAliases sets Go import path to import alias mappings.
func WithImportAliases(aliases map[string]string) Option {
	return func(c *Converter) {
		c.importAliases = aliases
	}
}

// WithOmitEmpty adds omitempty JSON tags to eligible struct fields.
func WithOmitEmpty(omitEmpty bool) Option {
	return func(c *Converter) {
		c.omitEmpty = omitEmpty
	}
}

// WithOmitZero adds omitzero JSON tags to eligible struct fields.
func WithOmitZero(omitZero bool) Option {
	return func(c *Converter) {
		c.omitZero = omitZero
	}
}

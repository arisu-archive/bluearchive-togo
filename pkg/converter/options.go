package converter

import "github.com/sirupsen/logrus"

// Option is a functional option for configuring the Converter
type Option func(*Converter)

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

// Package resolve selects target C# types by namespace filter or explicit roots
// and discovers their transitive cross-references.
package resolve

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
)

// DependencyExpander returns additional registry keys required by source
// semantics that are not visible through ordinary type references.
type DependencyExpander func(class *csharp.ClassInfo, registry *csharp.Registry) []string

// Option configures a Resolver.
type Option func(*Resolver)

// Resolver handles type selection and cross-reference discovery.
type Resolver struct {
	registry           *csharp.Registry
	namespaceMappings  map[string]string
	logger             *logrus.Logger
	dependencyExpander DependencyExpander
	mpIndex            *memorypack.Index
}

var (
	// ErrEmptyRoots indicates that ResolveRoots was called without any root types.
	ErrEmptyRoots = errors.New("at least one root type is required")
	// ErrEmptyRootName indicates an empty root type name in the roots slice.
	ErrEmptyRootName = errors.New("root type name cannot be empty")
)

// WithDependencyExpander configures explicit cross-reference expansion.
func WithDependencyExpander(expand DependencyExpander) Option {
	return func(r *Resolver) {
		r.dependencyExpander = expand
	}
}

// WithMemoryPackIndex configures MemoryPack resolution rules using a shared
// read-only memorypack.Index. Passing nil leaves JSON resolution mode active.
func WithMemoryPackIndex(index *memorypack.Index) Option {
	return func(r *Resolver) {
		r.mpIndex = index
	}
}

// New creates a new type resolver.
func New(
	registry *csharp.Registry,
	namespaceMappings map[string]string,
	logger *logrus.Logger,
	options ...Option,
) *Resolver {
	if logger == nil {
		logger = logrus.New()
		logger.SetOutput(io.Discard)
	}
	r := &Resolver{
		registry:          registry,
		namespaceMappings: namespaceMappings,
		logger:            logger,
	}
	for _, option := range options {
		if option != nil {
			option(r)
		}
	}
	return r
}

// MemoryPackDependencies returns all [MemoryPackUnion] subtype keys declared on class.
func MemoryPackDependencies(class *csharp.ClassInfo, registry *csharp.Registry) []string {
	return memorypack.UnionDependencies(class, registry)
}

// ResolveClasses filters classes by namespace and discovers cross-referenced types.
func (r *Resolver) ResolveClasses(namespaceFilter string) ([]*csharp.ClassInfo, error) {
	filteredClasses := r.filterByNamespace(namespaceFilter)
	if len(filteredClasses) == 0 {
		availableNamespaces := r.registry.GetNamespaces()
		return nil, fmt.Errorf("no classes found matching namespace filter: %q\nAvailable namespaces: %v",
			namespaceFilter, availableNamespaces)
	}

	crossReferenced := r.discoverCrossReferences(filteredClasses)
	return append(filteredClasses, crossReferenced...), nil
}

// ResolveRoots resolves explicit fully-qualified root C# types and discovers
// their transitive closure (including dependency expander targets).
func (r *Resolver) ResolveRoots(roots []string) ([]*csharp.ClassInfo, error) {
	if len(roots) == 0 {
		return nil, ErrEmptyRoots
	}
	seen := make(map[string]struct{}, len(roots))
	rootClasses := make([]*csharp.ClassInfo, 0, len(roots))
	for _, raw := range roots {
		root := strings.TrimSpace(raw)
		if root == "" {
			return nil, ErrEmptyRootName
		}
		class, ok := r.registry.Lookup(root)
		if !ok && !strings.Contains(root, ".") {
			class, ok = r.registry.Lookup("." + root)
		}
		if !ok {
			return nil, fmt.Errorf("root type %q not found in registry", root)
		}
		key := class.QualifiedName()
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		rootClasses = append(rootClasses, class)
	}

	crossReferenced := r.discoverCrossReferences(rootClasses)
	return append(rootClasses, crossReferenced...), nil
}

func (r *Resolver) filterByNamespace(pattern string) []*csharp.ClassInfo {
	if pattern == "" {
		return r.registry.GetAllClasses()
	}

	result := make([]*csharp.ClassInfo, 0)
	allClasses := r.registry.GetAllClasses()
	isWildcard := strings.HasSuffix(pattern, ".*")
	prefix := strings.TrimSuffix(pattern, ".*")

	for _, class := range allClasses {
		matched := class.Namespace == pattern
		if isWildcard {
			matched = strings.HasPrefix(class.Namespace, prefix)
		}
		if matched && !r.shouldSkipClass(class) {
			result = append(result, class)
		}
	}
	return result
}

func (r *Resolver) discoverCrossReferences(classes []*csharp.ClassInfo) []*csharp.ClassInfo {
	processed := make(map[string]bool, len(classes))
	for _, class := range classes {
		processed[class.QualifiedName()] = true
	}

	crossReferenced := make([]*csharp.ClassInfo, 0)
	queue := append([]*csharp.ClassInfo(nil), classes...)

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		referencedTypes := r.collectReferencedTypes(current)
		if r.dependencyExpander != nil {
			referencedTypes = append(referencedTypes, r.dependencyExpander(current, r.registry)...)
		}

		for _, typeName := range referencedTypes {
			class, ok := r.resolveCrossReference(current, typeName, processed)
			if !ok {
				continue
			}
			key := class.QualifiedName()
			r.logger.Infof("Cross-reference: %s.%s <- referenced by %s.%s",
				class.Namespace, class.Name, current.Namespace, current.Name)
			crossReferenced = append(crossReferenced, class)
			processed[key] = true
			queue = append(queue, class)
		}
	}

	return crossReferenced
}

func (r *Resolver) resolveCrossReference(
	_ *csharp.ClassInfo,
	typeName string,
	processed map[string]bool,
) (*csharp.ClassInfo, bool) {
	if processed[typeName] || csharp.IsPrimitiveType(typeName) {
		return nil, false
	}
	class, exists := r.registry.Lookup(typeName)
	if !exists || r.isNamespaceMapped(class.Namespace) {
		return nil, false
	}
	if csharp.IsInfrastructureNamespace(class.Namespace) {
		r.logger.Debugf("Skipping infrastructure type: %s.%s", class.Namespace, class.Name)
		return nil, false
	}
	if processed[class.QualifiedName()] {
		return nil, false
	}
	return class, true
}

func (r *Resolver) isNamespaceMapped(namespace string) bool {
	_, mapped := r.namespaceMappings[namespace]
	return mapped
}

func (r *Resolver) shouldSkipClass(class *csharp.ClassInfo) bool {
	if csharp.IsGenericCollectionType(class.Name) {
		return true
	}
	if r.mpIndex != nil && memorypack.IsHelperClass(class) {
		return true
	}
	for _, prop := range class.Properties {
		if csharp.IsGenericTypeParameter(prop.Type) {
			r.logger.Debugf("Skipping generic class %s.%s with unresolved type parameter in property %s: %s",
				class.Namespace, class.Name, prop.Name, prop.Type)
			return true
		}
	}
	for _, field := range class.Fields {
		if csharp.IsGenericTypeParameter(field.Type) {
			r.logger.Debugf("Skipping generic class %s.%s with unresolved type parameter in field %s: %s",
				class.Namespace, class.Name, field.Name, field.Type)
			return true
		}
	}
	return false
}

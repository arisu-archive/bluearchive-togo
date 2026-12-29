package schema

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
)

// Option configures Build.
type Option func(*buildConfig)

type buildConfig struct {
	memoryPack        bool
	mpIndex           *memorypack.Index
	roots             []string
	namespaceMappings map[string]string
}

var errNilRegistry = errors.New("build schema: registry is nil")

// WithMemoryPack enables MemoryPack schema normalization. If no index is
// supplied via WithMemoryPackIndex, Build constructs a read-only index from the registry.
func WithMemoryPack() Option {
	return func(c *buildConfig) {
		c.memoryPack = true
	}
}

// WithMemoryPackIndex enables MemoryPack schema normalization using a shared
// read-only memorypack.Index. Passing nil leaves JSON normalization active.
func WithMemoryPackIndex(index *memorypack.Index) Option {
	return func(c *buildConfig) {
		c.mpIndex = index
		c.memoryPack = index != nil
	}
}

// WithRoots records the requested root C# type names on the built Schema.
func WithRoots(roots []string) Option {
	return func(c *buildConfig) {
		c.roots = slices.Clone(roots)
	}
}

// WithNamespaceMappings supplies mapped external namespaces for lookup
// disambiguation during schema normalization.
func WithNamespaceMappings(mappings map[string]string) Option {
	return func(c *buildConfig) {
		c.namespaceMappings = mappings
	}
}

// Build normalizes selected parser metadata without mutating it.
func Build(classes []*csharp.ClassInfo, registry *csharp.Registry, options ...Option) (*Schema, error) {
	if registry == nil {
		return nil, errNilRegistry
	}
	var cfg buildConfig
	for _, option := range options {
		if option != nil {
			option(&cfg)
		}
	}

	selected, err := collectSelectedKeys(classes)
	if err != nil {
		return nil, err
	}

	mpIndex := cfg.mpIndex
	if cfg.memoryPack && mpIndex == nil {
		mpIndex = memorypack.NewIndex(registry, cfg.namespaceMappings)
	}

	mpCtx := mpNormalizeContext{
		registry:          registry,
		selected:          selected,
		namespaceMappings: cfg.namespaceMappings,
		index:             mpIndex,
	}
	declarations, err := normalizeDeclarations(classes, mpCtx, cfg.memoryPack)
	if err != nil {
		return nil, err
	}

	if !cfg.memoryPack {
		attachPolymorphicSpecs(declarations, registry, selected)
	}

	ordered, err := orderDeclarations(declarations, registry)
	if err != nil {
		return nil, err
	}

	definitions := buildTypeDefinitions(registry, mpIndex)

	var selectedBaseReferrers map[string]string
	if cfg.memoryPack {
		selectedBaseReferrers = collectSelectedBaseReferrers(classes, registry, cfg.namespaceMappings)
	}

	resolvedRoots, err := resolveRoots(cfg.roots, registry)
	if err != nil {
		return nil, err
	}

	return &Schema{
		Declarations:          ordered,
		Roots:                 resolvedRoots,
		definitions:           definitions,
		selectedBaseReferrers: selectedBaseReferrers,
	}, nil
}

func collectSelectedKeys(classes []*csharp.ClassInfo) (map[string]struct{}, error) {
	selected := make(map[string]struct{}, len(classes))
	for i, class := range classes {
		if class == nil {
			return nil, fmt.Errorf("build schema: class at index %d is nil", i)
		}
		key := class.QualifiedName()
		if _, exists := selected[key]; exists {
			return nil, fmt.Errorf("build schema: duplicate selected class %s", key)
		}
		selected[key] = struct{}{}
	}
	return selected, nil
}

func normalizeDeclarations(
	classes []*csharp.ClassInfo,
	mpCtx mpNormalizeContext,
	memoryPack bool,
) (map[string]*Declaration, error) {
	declarations := make(map[string]*Declaration, len(classes))
	for _, class := range classes {
		var (
			declaration *Declaration
			err         error
		)
		if memoryPack {
			declaration, err = mpCtx.normalize(class)
		} else {
			declaration, err = normalizeJSONDeclaration(class)
		}
		if err != nil {
			return nil, err
		}
		declarations[class.QualifiedName()] = declaration
	}
	return declarations, nil
}

func attachPolymorphicSpecs(
	declarations map[string]*Declaration,
	registry *csharp.Registry,
	selected map[string]struct{},
) {
	for key, declaration := range declarations {
		if declaration.Converter != ConverterTBGEncounterDB {
			continue
		}
		declaration.Polymorphic = buildPolymorphicSpec(declaration, registry, selected)
		if declaration.Polymorphic != nil && len(declaration.Polymorphic.Cases) == 0 {
			declaration.Polymorphic = nil
		}
		declarations[key] = declaration
	}
}

func buildTypeDefinitions(registry *csharp.Registry, mpIndex *memorypack.Index) map[string]*TypeDefinition {
	allClasses := registry.GetAllClasses()
	definitions := make(map[string]*TypeDefinition, len(allClasses))
	for _, class := range allClasses {
		converter, err := ParseConverter(class.JsonConverter)
		if err != nil {
			// Unsupported converters on types outside the selected schema do not
			// affect generation. Selected declarations were validated above.
			converter = ConverterNone
		}
		key := class.QualifiedName()
		definitions[key] = &TypeDefinition{
			Name:                   class.Name,
			Namespace:              class.Namespace,
			IsInterface:            class.IsInterface,
			IsEnum:                 class.IsEnum,
			IsStruct:               class.IsStruct,
			IsFlags:                class.IsFlags,
			IsUnmanaged:            mpIndex.IsUnmanaged(key),
			EnumUnderlyingType:     class.EnumUnderlyingType,
			IsAbstract:             class.IsAbstract,
			IsCollectionSubclass:   class.IsCollectionSubclass(),
			HasSerializableMembers: class.HasSerializableMembers(),
			IsMemoryPackable:       class.IsMemoryPackable,
			IsMemoryPackUnion:      len(class.MemoryPackUnions) > 0,
			IsMemoryPackOpaque:     mpIndex.IsOpaque(class),
			Converter:              converter,
			EnumValues:             slices.Clone(class.EnumValues),
		}
	}
	return definitions
}

func resolveRoots(roots []string, registry *csharp.Registry) ([]string, error) {
	resolvedRoots := make([]string, 0, len(roots))
	for _, rawRoot := range roots {
		root := strings.TrimSpace(rawRoot)
		if root == "" {
			continue
		}
		if target, ok := registry.Lookup(root); ok {
			resolvedRoots = append(resolvedRoots, target.QualifiedName())
			continue
		}
		if !strings.Contains(root, ".") {
			if target, ok := registry.Lookup("." + root); ok {
				resolvedRoots = append(resolvedRoots, target.QualifiedName())
				continue
			}
		}
		return nil, fmt.Errorf("build schema: root type %q not found in registry", root)
	}
	return resolvedRoots, nil
}

type baseReferrerWalker struct {
	registry          *csharp.Registry
	namespaceMappings map[string]string
	referrers         map[string]string
}

func collectSelectedBaseReferrers(
	classes []*csharp.ClassInfo,
	registry *csharp.Registry,
	namespaceMappings map[string]string,
) map[string]string {
	sortedClasses := slices.Clone(classes)
	slices.SortFunc(sortedClasses, func(a, b *csharp.ClassInfo) int {
		return cmp.Compare(a.QualifiedName(), b.QualifiedName())
	})

	walker := baseReferrerWalker{
		registry:          registry,
		namespaceMappings: namespaceMappings,
		referrers:         make(map[string]string),
	}
	for _, root := range sortedClasses {
		if root == nil || root.IsEnum {
			continue
		}
		walker.walkRoot(root, root.QualifiedName())
	}
	return walker.referrers
}

func (w baseReferrerWalker) walkRoot(root *csharp.ClassInfo, rootKey string) {
	visited := make(map[string]bool)
	var walk func(*csharp.ClassInfo)
	walk = func(cur *csharp.ClassInfo) {
		scope := cur.Scope()
		for _, rawBase := range cur.BaseTypes {
			expr, err := csharp.ParseTypeExpr(rawBase)
			if err != nil || expr.Kind != csharp.TypeNamed {
				continue
			}
			if memorypack.IsFrameworkInterface(expr.Name) || expr.IsGenericCollectionBase() {
				continue
			}
			target, ok := w.registry.ResolveScoped(expr.Name, scope, w.namespaceMappings)
			if !ok {
				continue
			}
			targetKey := target.QualifiedName()
			if _, exists := w.referrers[targetKey]; !exists {
				w.referrers[targetKey] = rootKey
			}
			if visited[targetKey] {
				continue
			}
			visited[targetKey] = true
			walk(target)
		}
	}
	walk(root)
}

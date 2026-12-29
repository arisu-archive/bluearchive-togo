package golang

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/artifact"
	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

// MemoryPackGenerator emits strongly-typed Go MemoryPack DAO artifacts targeting
// github.com/arisu-archive/memorypack-go/v2 from a normalized shared Schema.
type MemoryPackGenerator struct {
	config Config
}

type memoryPackContext struct {
	schema            *schema.Schema
	config            Config
	declByKey         map[string]*schema.Declaration
	seenShortNames    map[string]string
	packageIdents     map[string]string
	emittedFilesLower map[string]string
	baseTypeRefs      map[string]string
	opaqueMarkers     map[string]*schema.TypeDefinition
	unions            []*schema.Declaration
	unionMembership   map[string][]*schema.Declaration // concrete member QualifiedName -> sorted union decls.
	baseClassByDecl   map[string]*schema.Declaration   // decl QualifiedName -> direct base class decl (if any).
	embeddedBases     map[string]bool                  // decl QualifiedName -> true if subclassed by another selected decl.
	importAliases     map[string]string
	namespaceMappings map[string]string
}

const memoryPackImportPath = "github.com/arisu-archive/memorypack-go/v2"

// NewMemoryPack creates a go-memorypack generator.
func NewMemoryPack(config Config) *MemoryPackGenerator {
	config.NamespaceMappings = cloneStringMap(config.NamespaceMappings)
	config.ImportAliases = cloneStringMap(config.ImportAliases)
	return &MemoryPackGenerator{config: config}
}

// Name returns the output target name.
func (*MemoryPackGenerator) Name() string { return "go-memorypack" }

// Generate emits unity_types.go, unions.go, decode.go, and one Go file per declaration.
func (g *MemoryPackGenerator) Generate(s *schema.Schema) ([]artifact.Artifact, error) {
	if s == nil {
		return nil, fmt.Errorf("generate go-memorypack models: %w", errNilSchema)
	}
	if strings.TrimSpace(g.config.PackageName) == "" {
		return nil, fmt.Errorf("generate go-memorypack models: %w", errEmptyPackage)
	}

	declarations := slices.Clone(s.Declarations)
	for i, declaration := range declarations {
		if declaration == nil {
			return nil, fmt.Errorf("generate go-memorypack models: declaration at index %d is nil", i)
		}
	}
	slices.SortFunc(declarations, func(a, b *schema.Declaration) int {
		return cmp.Compare(a.QualifiedName(), b.QualifiedName())
	})

	ctx, err := newMemoryPackContext(s, declarations, g.config)
	if err != nil {
		return nil, err
	}

	return ctx.emitAll(declarations, s.Roots)
}

func (c *memoryPackContext) emitAll(declarations []*schema.Declaration, roots []string) ([]artifact.Artifact, error) {
	artifacts := []artifact.Artifact{
		{Path: unityTypesFileName, Content: []byte(getMemoryPackUnityTypesFile(c.config.PackageName))},
	}
	if len(c.unions) > 0 {
		unionsFile, err := c.emitUnionsFile()
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, artifact.Artifact{
			Path:    unionsFileName,
			Content: []byte(unionsFile),
		})
	}
	if len(roots) > 0 {
		decodeFile, err := c.emitDecodeFile(roots)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, artifact.Artifact{
			Path:    decodeFileName,
			Content: []byte(decodeFile),
		})
	}
	for _, declaration := range declarations {
		content, err := c.emitDeclaration(declaration)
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
	return c.appendOpaqueArtifacts(artifacts), nil
}

func (c *memoryPackContext) appendOpaqueArtifacts(artifacts []artifact.Artifact) []artifact.Artifact {
	if len(c.opaqueMarkers) == 0 {
		return artifacts
	}
	opaqueKeys := make([]string, 0, len(c.opaqueMarkers))
	for key := range c.opaqueMarkers {
		opaqueKeys = append(opaqueKeys, key)
	}
	slices.Sort(opaqueKeys)
	for _, key := range opaqueKeys {
		def := c.opaqueMarkers[key]
		artifacts = append(artifacts, artifact.Artifact{
			Path:    def.Name + ".go",
			Content: []byte(c.emitOpaqueMarkerFile(def)),
		})
	}
	return artifacts
}

func newMemoryPackContext(
	s *schema.Schema,
	declarations []*schema.Declaration,
	config Config,
) (*memoryPackContext, error) {
	ctx := &memoryPackContext{
		schema:            s,
		config:            config,
		declByKey:         make(map[string]*schema.Declaration, len(declarations)),
		seenShortNames:    make(map[string]string, len(declarations)),
		packageIdents:     make(map[string]string, len(declarations)*2+16),
		emittedFilesLower: make(map[string]string, len(declarations)+8),
		baseTypeRefs:      make(map[string]string),
		opaqueMarkers:     make(map[string]*schema.TypeDefinition),
		unionMembership:   make(map[string][]*schema.Declaration),
		baseClassByDecl:   make(map[string]*schema.Declaration),
		embeddedBases:     make(map[string]bool),
		importAliases:     cloneStringMap(config.ImportAliases),
		namespaceMappings: cloneStringMap(config.NamespaceMappings),
	}
	if ctx.importAliases == nil {
		ctx.importAliases = make(map[string]string)
	}
	if _, exists := ctx.importAliases[memoryPackImportPath]; !exists {
		ctx.importAliases[memoryPackImportPath] = "memorypack"
	}

	ctx.emittedFilesLower[unityTypesFileName] = unityTypesFileName
	for _, unityType := range []string{unityTypeVector2, unityTypeVector3, unityTypeVector4, unityTypeQuaternion, unityTypeColor} {
		ctx.packageIdents[unityType] = unityTypesFileName
	}

	if err := ctx.indexDeclarations(declarations); err != nil {
		return nil, err
	}
	if err := ctx.buildUnionMembership(); err != nil {
		return nil, err
	}
	if err := ctx.resolveBaseClasses(declarations); err != nil {
		return nil, err
	}
	ctx.recordPackageIdentifiers(declarations, s.Roots)
	return ctx, nil
}

func (c *memoryPackContext) indexDeclarations(declarations []*schema.Declaration) error {
	for _, decl := range declarations {
		key := decl.QualifiedName()
		if prev, dup := c.seenShortNames[decl.Name]; dup {
			return fmt.Errorf("duplicate Go type name %q across %s and %s", decl.Name, prev, key)
		}
		c.seenShortNames[decl.Name] = key
		c.declByKey[key] = decl
		if len(decl.MemoryPackUnions) > 0 {
			c.unions = append(c.unions, decl)
		}
	}
	slices.SortFunc(c.unions, func(a, b *schema.Declaration) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return nil
}

func (c *memoryPackContext) buildUnionMembership() error {
	for _, unionDecl := range c.unions {
		for _, member := range unionDecl.MemoryPackUnions {
			target, ok := c.declByKey[member.QualifiedName]
			if !ok {
				return fmt.Errorf(
					"union %s tag %d references unresolved member %s",
					unionDecl.QualifiedName(),
					member.Tag,
					member.QualifiedName,
				)
			}
			if target.IsAbstract {
				continue
			}
			c.unionMembership[member.QualifiedName] = append(c.unionMembership[member.QualifiedName], unionDecl)
		}
	}
	for key, list := range c.unionMembership {
		slices.SortFunc(list, func(a, b *schema.Declaration) int {
			return cmp.Compare(a.Name, b.Name)
		})
		c.unionMembership[key] = list
	}
	return nil
}

func (c *memoryPackContext) resolveBaseClasses(declarations []*schema.Declaration) error {
	for _, decl := range declarations {
		if decl.IsEnum || decl.IsStruct || decl.IsInterface || isMemoryPackCollectionDecl(decl) {
			continue
		}
		baseDecl, err := c.resolveBaseClass(decl)
		if err != nil {
			return fmt.Errorf("resolve base class of %s: %w", decl.QualifiedName(), err)
		}
		if baseDecl != nil {
			c.baseClassByDecl[decl.QualifiedName()] = baseDecl
			c.embeddedBases[baseDecl.QualifiedName()] = true
		}
	}
	return nil
}

func (c *memoryPackContext) recordPackageIdentifiers(declarations []*schema.Declaration, roots []string) {
	if len(c.unions) > 0 {
		c.emittedFilesLower[unionsFileName] = unionsFileName
	}
	if len(roots) > 0 {
		c.emittedFilesLower[decodeFileName] = decodeFileName
		c.packageIdents["validateFiniteFloats"] = decodeFileName
		for _, rootKey := range roots {
			if decl, ok := c.declByKey[rootKey]; ok {
				fnName := memoryPackDecodeFuncName(decl.Name)
				c.packageIdents[fnName] = decodeFileName + " (" + fnName + ")"
			}
		}
	}
	for _, decl := range declarations {
		c.recordDeclIdentifiers(decl)
	}
}

func (c *memoryPackContext) recordDeclIdentifiers(decl *schema.Declaration) {
	key := decl.QualifiedName()
	c.packageIdents[decl.Name] = key
	c.emittedFilesLower[strings.ToLower(decl.Name+".go")] = key
	if c.needsSplitBase(decl) {
		c.packageIdents[decl.Name+"Base"] = key + " (split base)"
	}
	if decl.IsEnum {
		for _, ev := range decl.EnumValues {
			c.packageIdents[decl.Name+"_"+ev.Name] = key + "." + ev.Name
		}
		return
	}
	for _, base := range decl.BaseTypes {
		if base.Kind != csharp.TypeNamed || isMemoryPackFrameworkBase(base.Name) {
			continue
		}
		if len(base.Arguments) > 0 && base.IsGenericCollectionBase() {
			continue
		}
		if def, err := c.schema.Resolve(base.Name, decl.Scope(), c.namespaceMappings); err == nil {
			if _, exists := c.baseTypeRefs[def.QualifiedName()]; !exists {
				c.baseTypeRefs[def.QualifiedName()] = key
			}
		}
	}
}

func (c *memoryPackContext) resolveBaseClass(decl *schema.Declaration) (*schema.Declaration, error) {
	var resolvedBase *schema.Declaration
	for _, base := range decl.BaseTypes {
		if base.Kind != csharp.TypeNamed {
			return nil, fmt.Errorf("unsupported base type %q", base.String())
		}
		if isMemoryPackFrameworkBase(base.Name) {
			continue
		}
		if len(base.Arguments) > 0 {
			def, err := c.schema.Resolve(base.Name, decl.Scope(), c.namespaceMappings)
			if err != nil {
				return nil, fmt.Errorf("unresolved generic base type %q: %w", base.String(), err)
			}
			if def.IsInterface {
				continue
			}
			return nil, fmt.Errorf("unsupported generic base class %q", base.String())
		}
		def, err := c.schema.Resolve(base.Name, decl.Scope(), c.namespaceMappings)
		if err != nil {
			return nil, fmt.Errorf("unresolved base type %q: %w", base.String(), err)
		}
		if def.IsInterface {
			continue
		}
		baseDecl, ok := c.declByKey[def.QualifiedName()]
		if !ok {
			return nil, fmt.Errorf("base class %s is not in selected schema", def.QualifiedName())
		}
		resolvedBase = baseDecl
	}
	return resolvedBase, nil
}

func (*memoryPackContext) isUnion(decl *schema.Declaration) bool {
	return len(decl.MemoryPackUnions) > 0
}

func (c *memoryPackContext) isUnionMember(decl *schema.Declaration) bool {
	return len(c.unionMembership[decl.QualifiedName()]) > 0
}

// needsSplitBase reports whether decl's inheritable fields must be placed in
// a separate <Name>Base struct (so union interfaces can have fields and so
// concrete union members that are also subclassed never promote MarshalJSON).
func (c *memoryPackContext) needsSplitBase(decl *schema.Declaration) bool {
	key := decl.QualifiedName()
	if c.isUnion(decl) {
		return c.embeddedBases[key] || len(decl.Members) > 0 || c.baseClassByDecl[key] != nil
	}
	return c.isUnionMember(decl) && c.embeddedBases[key]
}

func (c *memoryPackContext) embeddedStructName(baseDecl *schema.Declaration) string {
	if c.needsSplitBase(baseDecl) {
		return baseDecl.Name + "Base"
	}
	return baseDecl.Name
}

func memoryPackDecodeFuncName(declName string) string {
	shortName := strings.TrimSuffix(declName, "DAO")
	if shortName == "" {
		shortName = declName
	}
	return "Decode" + shortName
}

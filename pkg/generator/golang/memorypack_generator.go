package golang

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
)

const memoryPackImportPath = "github.com/arisu-archive/memorypack-go/v2"

// MemoryPackGenerator emits strongly-typed Go MemoryPack DAO artifacts targeting
// github.com/arisu-archive/memorypack-go/v2 from a normalized shared Schema.
type MemoryPackGenerator struct {
	config Config
}

// NewMemoryPack creates a go-memorypack generator.
func NewMemoryPack(config Config) *MemoryPackGenerator {
	config.NamespaceMappings = cloneStringMap(config.NamespaceMappings)
	config.ImportAliases = cloneStringMap(config.ImportAliases)
	return &MemoryPackGenerator{config: config}
}

// Name returns the output target name.
func (*MemoryPackGenerator) Name() string { return "go-memorypack" }

// Generate emits unity_types.go, unions.go, decode.go, and one Go file per declaration.
func (g *MemoryPackGenerator) Generate(schema *types.Schema) ([]generator.Artifact, error) {
	if schema == nil {
		return nil, fmt.Errorf("generate go-memorypack models: schema is nil")
	}
	if strings.TrimSpace(g.config.PackageName) == "" {
		return nil, fmt.Errorf("generate go-memorypack models: package name is empty")
	}

	declarations := append([]*types.Declaration(nil), schema.Declarations...)
	for i, declaration := range declarations {
		if declaration == nil {
			return nil, fmt.Errorf("generate go-memorypack models: declaration at index %d is nil", i)
		}
	}
	sort.Slice(declarations, func(i, j int) bool {
		return declarations[i].QualifiedName() < declarations[j].QualifiedName()
	})

	ctx, err := newMemoryPackContext(schema, declarations, g.config)
	if err != nil {
		return nil, err
	}

	artifacts := []generator.Artifact{
		{Path: "unity_types.go", Content: []byte(getMemoryPackUnityTypesFile(g.config.PackageName))},
	}

	if len(ctx.unions) > 0 {
		unionsFile, err := ctx.emitUnionsFile()
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, generator.Artifact{
			Path:    "unions.go",
			Content: []byte(unionsFile),
		})
	}

	if len(schema.Roots) > 0 {
		decodeFile, err := ctx.emitDecodeFile(schema.Roots)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, generator.Artifact{
			Path:    "decode.go",
			Content: []byte(decodeFile),
		})
	}

	for _, declaration := range declarations {
		content, err := ctx.emitDeclaration(declaration)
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
	if len(ctx.opaqueMarkers) > 0 {
		opaqueKeys := make([]string, 0, len(ctx.opaqueMarkers))
		for key := range ctx.opaqueMarkers {
			opaqueKeys = append(opaqueKeys, key)
		}
		sort.Strings(opaqueKeys)
		for _, key := range opaqueKeys {
			def := ctx.opaqueMarkers[key]
			artifacts = append(artifacts, generator.Artifact{
				Path:    def.Name + ".go",
				Content: []byte(ctx.emitOpaqueMarkerFile(def)),
			})
		}
	}
	return artifacts, nil
}

type memoryPackContext struct {
	schema            *types.Schema
	config            Config
	declByKey         map[string]*types.Declaration
	seenShortNames    map[string]string
	packageIdents     map[string]string
	emittedFilesLower map[string]string
	baseTypeRefs      map[string]string
	opaqueMarkers     map[string]*types.TypeDefinition
	unions            []*types.Declaration
	unionMembership   map[string][]*types.Declaration // concrete member QualifiedName -> sorted union decls
	baseClassByDecl   map[string]*types.Declaration   // decl QualifiedName -> direct base class decl (if any)
	embeddedBases     map[string]bool                 // decl QualifiedName -> true if subclassed by another selected decl
	importAliases     map[string]string
	namespaceMappings map[string]string
}

func newMemoryPackContext(
	schema *types.Schema,
	declarations []*types.Declaration,
	config Config,
) (*memoryPackContext, error) {
	ctx := &memoryPackContext{
		schema:            schema,
		config:            config,
		declByKey:         make(map[string]*types.Declaration, len(declarations)),
		seenShortNames:    make(map[string]string, len(declarations)),
		packageIdents:     make(map[string]string, len(declarations)*2+16),
		emittedFilesLower: make(map[string]string, len(declarations)+8),
		baseTypeRefs:      make(map[string]string),
		opaqueMarkers:     make(map[string]*types.TypeDefinition),
		unionMembership:   make(map[string][]*types.Declaration),
		baseClassByDecl:   make(map[string]*types.Declaration),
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

	ctx.emittedFilesLower["unity_types.go"] = "unity_types.go"
	for _, unityType := range []string{"Vector2", "Vector3", "Vector4", "Quaternion", "Color"} {
		ctx.packageIdents[unityType] = "unity_types.go"
	}

	for _, decl := range declarations {
		key := decl.QualifiedName()
		if prev, dup := ctx.seenShortNames[decl.Name]; dup {
			return nil, fmt.Errorf("duplicate Go type name %q across %s and %s", decl.Name, prev, key)
		}
		ctx.seenShortNames[decl.Name] = key
		ctx.declByKey[key] = decl
		if len(decl.MemoryPackUnions) > 0 {
			ctx.unions = append(ctx.unions, decl)
		}
	}
	sort.Slice(ctx.unions, func(i, j int) bool {
		return ctx.unions[i].Name < ctx.unions[j].Name
	})

	// Build union membership for concrete union members.
	for _, unionDecl := range ctx.unions {
		for _, member := range unionDecl.MemoryPackUnions {
			target, ok := ctx.declByKey[member.QualifiedName]
			if !ok {
				return nil, fmt.Errorf(
					"union %s tag %d references unresolved member %s",
					unionDecl.QualifiedName(),
					member.Tag,
					member.QualifiedName,
				)
			}
			if target.IsAbstract {
				continue
			}
			ctx.unionMembership[member.QualifiedName] = append(ctx.unionMembership[member.QualifiedName], unionDecl)
		}
	}
	for key, list := range ctx.unionMembership {
		sort.Slice(list, func(i, j int) bool {
			return list[i].Name < list[j].Name
		})
		ctx.unionMembership[key] = list
	}

	// Resolve direct base class for each class declaration.
	for _, decl := range declarations {
		if decl.IsEnum || decl.IsStruct || decl.IsInterface || isMemoryPackCollectionDecl(decl) {
			continue
		}
		baseDecl, err := ctx.resolveBaseClass(decl)
		if err != nil {
			return nil, fmt.Errorf("resolve base class of %s: %w", decl.QualifiedName(), err)
		}
		if baseDecl != nil {
			ctx.baseClassByDecl[decl.QualifiedName()] = baseDecl
			ctx.embeddedBases[baseDecl.QualifiedName()] = true
		}
	}

	// Record all emitted package-level Go identifiers, case-insensitive filenames,
	// and non-framework base references so opaque markers can never collide with
	// declarations, split bases, Unity builtins, Decode* roots, or selected bases.
	if len(ctx.unions) > 0 {
		ctx.emittedFilesLower["unions.go"] = "unions.go"
	}
	if len(schema.Roots) > 0 {
		ctx.emittedFilesLower["decode.go"] = "decode.go"
		ctx.packageIdents["validateFiniteFloats"] = "decode.go"
		for _, rootKey := range schema.Roots {
			if decl, ok := ctx.declByKey[rootKey]; ok {
				fnName := memoryPackDecodeFuncName(decl.Name)
				ctx.packageIdents[fnName] = "decode.go (" + fnName + ")"
			}
		}
	}
	for _, decl := range declarations {
		key := decl.QualifiedName()
		ctx.packageIdents[decl.Name] = key
		ctx.emittedFilesLower[strings.ToLower(decl.Name+".go")] = key
		if ctx.needsSplitBase(decl) {
			ctx.packageIdents[decl.Name+"Base"] = key + " (split base)"
		}
		if decl.IsEnum {
			for _, ev := range decl.EnumValues {
				ctx.packageIdents[decl.Name+"_"+ev.Name] = key + "." + ev.Name
			}
			continue
		}
		for _, base := range decl.BaseTypes {
			if base.Kind != types.TypeNamed || isMemoryPackFrameworkBase(base.Name) {
				continue
			}
			if len(base.Arguments) > 0 && isCollectionBaseExpr(base) {
				continue
			}
			if def, err := ctx.schema.Resolve(base.Name, decl.Scope(), ctx.namespaceMappings); err == nil {
				if _, exists := ctx.baseTypeRefs[def.QualifiedName()]; !exists {
					ctx.baseTypeRefs[def.QualifiedName()] = key
				}
			}
		}
	}

	return ctx, nil
}

func memoryPackDecodeFuncName(declName string) string {
	shortName := strings.TrimSuffix(declName, "DAO")
	if shortName == "" {
		shortName = declName
	}
	return "Decode" + shortName
}

func isCollectionBaseExpr(base types.TypeExpr) bool {
	if base.Kind != types.TypeNamed {
		return false
	}
	short := base.Name
	if idx := strings.LastIndexByte(short, '.'); idx >= 0 {
		short = short[idx+1:]
	}
	switch short {
	case "KeyedCollection":
		return len(base.Arguments) == 2
	case "Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
		return len(base.Arguments) == 1
	default:
		return false
	}
}

func isMemoryPackCollectionDecl(decl *types.Declaration) bool {
	if decl.MemoryPackGenerateType == "Collection" {
		return true
	}
	for _, base := range decl.BaseTypes {
		if base.Kind != types.TypeNamed {
			continue
		}
		switch base.Name {
		case "KeyedCollection":
			if len(base.Arguments) == 2 {
				return true
			}
		case "Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
			if len(base.Arguments) == 1 {
				return true
			}
		}
	}
	return false
}

func (c *memoryPackContext) resolveBaseClass(decl *types.Declaration) (*types.Declaration, error) {
	var resolvedBase *types.Declaration
	for _, base := range decl.BaseTypes {
		if base.Kind != types.TypeNamed {
			return nil, fmt.Errorf("unsupported base type %q", describeType(base))
		}
		if isMemoryPackFrameworkBase(base.Name) {
			continue
		}
		if len(base.Arguments) > 0 {
			def, err := c.schema.Resolve(base.Name, decl.Scope(), c.namespaceMappings)
			if err != nil {
				return nil, fmt.Errorf("unresolved generic base type %q: %w", describeType(base), err)
			}
			if def.IsInterface {
				continue
			}
			return nil, fmt.Errorf("unsupported generic base class %q", describeType(base))
		}
		def, err := c.schema.Resolve(base.Name, decl.Scope(), c.namespaceMappings)
		if err != nil {
			return nil, fmt.Errorf("unresolved base type %q: %w", describeType(base), err)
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

func (c *memoryPackContext) isUnion(decl *types.Declaration) bool {
	return len(decl.MemoryPackUnions) > 0
}

func (c *memoryPackContext) isUnionMember(decl *types.Declaration) bool {
	return len(c.unionMembership[decl.QualifiedName()]) > 0
}

// needsSplitBase reports whether decl's inheritable fields must be placed in
// a separate <Name>Base struct (so union interfaces can have fields and so
// concrete union members that are also subclassed never promote MarshalJSON).
func (c *memoryPackContext) needsSplitBase(decl *types.Declaration) bool {
	key := decl.QualifiedName()
	if c.isUnion(decl) {
		return c.embeddedBases[key] || len(decl.Members) > 0 || c.baseClassByDecl[key] != nil
	}
	return c.isUnionMember(decl) && c.embeddedBases[key]
}

func (c *memoryPackContext) embeddedStructName(baseDecl *types.Declaration) string {
	if c.needsSplitBase(baseDecl) {
		return baseDecl.Name + "Base"
	}
	return baseDecl.Name
}

func (c *memoryPackContext) emitDeclaration(decl *types.Declaration) (string, error) {
	var (
		code *emittedCode
		err  error
	)
	switch {
	case decl.IsEnum:
		code, err = emitMemoryPackEnum(decl)
	case c.isUnion(decl):
		code, err = c.emitUnionDecl(decl)
	case isMemoryPackCollectionDecl(decl):
		if decl.IsAbstract || decl.IsInterface {
			return "", fmt.Errorf("abstract or interface type %s has no [MemoryPackUnion] attributes", decl.QualifiedName())
		}
		code, err = c.emitCollectionType(decl)
	default:
		code, err = c.emitStructOrClass(decl)
	}
	if err != nil {
		return "", err
	}
	if code == nil || code.code == "" {
		return "", nil
	}
	return assembleGoFile(c.config.PackageName, c.importAliases, code), nil
}

func (c *memoryPackContext) emitCollectionType(decl *types.Declaration) (*emittedCode, error) {
	var elemExpr types.TypeExpr
	if base, ok := keyedCollectionBase(decl); ok && len(base.Arguments) == 2 {
		elemExpr = base.Arguments[1]
	} else if base, ok := collectionBase(decl); ok && len(base.Arguments) == 1 {
		elemExpr = base.Arguments[0]
	} else {
		return nil, fmt.Errorf("collection declaration %s has no supported collection base", decl.QualifiedName())
	}
	elemType, imports, err := c.mapElement(elemExpr, decl.Scope())
	if err != nil {
		return nil, fmt.Errorf("map collection element type: %w", err)
	}
	return &emittedCode{
		code:    fmt.Sprintf("type %s []%s\n", decl.Name, elemType),
		imports: imports,
	}, nil
}

func (c *memoryPackContext) emitOpaqueMarkerFile(def *types.TypeDefinition) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s interface {\n", def.Name)
	fmt.Fprintf(&builder, "\tis%s()\n", def.Name)
	builder.WriteString("}\n")
	return assembleGoFile(c.config.PackageName, c.importAliases, &emittedCode{
		code: builder.String(),
	})
}

func (c *memoryPackContext) emitUnionDecl(decl *types.Declaration) (*emittedCode, error) {
	var builder strings.Builder
	imports := make(map[string]bool)

	fmt.Fprintf(&builder, "type %s interface {\n", decl.Name)
	fmt.Fprintf(&builder, "\tis%s()\n", decl.Name)
	builder.WriteString("}\n")

	if c.needsSplitBase(decl) {
		builder.WriteByte('\n')
		if err := c.writeStructDef(&builder, decl.Name+"Base", decl, imports); err != nil {
			return nil, err
		}
	}

	return &emittedCode{code: builder.String(), imports: importList(imports)}, nil
}

func (c *memoryPackContext) emitStructOrClass(decl *types.Declaration) (*emittedCode, error) {
	var builder strings.Builder
	imports := make(map[string]bool)
	key := decl.QualifiedName()

	if c.needsSplitBase(decl) {
		baseName := decl.Name + "Base"
		if err := c.writeStructDef(&builder, baseName, decl, imports); err != nil {
			return nil, err
		}
		builder.WriteByte('\n')
		fmt.Fprintf(&builder, "type %s struct {\n", decl.Name)
		fmt.Fprintf(&builder, "\t%s\n", baseName)
		builder.WriteString("}\n")
	} else {
		if err := c.writeStructDef(&builder, decl.Name, decl, imports); err != nil {
			return nil, err
		}
	}

	if decl.IsStruct && decl.IsUnmanaged {
		fmt.Fprintf(&builder, "\nfunc (%s) MemoryPackUnmanaged() {}\n", decl.Name)
	}

	if unions := c.unionMembership[key]; len(unions) > 0 {
		for _, unionDecl := range unions {
			fmt.Fprintf(&builder, "\nfunc (*%s) is%s() {}\n", decl.Name, unionDecl.Name)
		}
		imports["encoding/json"] = true
		fmt.Fprintf(&builder, "\nfunc (v %s) MarshalJSON() ([]byte, error) {\n", decl.Name)
		fmt.Fprintf(&builder, "\ttype alias %s\n", decl.Name)
		builder.WriteString("\treturn json.Marshal(struct {\n")
		builder.WriteString("\t\tMemoryPackJSONType string `json:\"$type\"`\n")
		builder.WriteString("\t\talias\n")
		builder.WriteString("\t}{\n")
		fmt.Fprintf(&builder, "\t\tMemoryPackJSONType: %q,\n", decl.Name)
		builder.WriteString("\t\talias:              alias(v),\n")
		builder.WriteString("\t})\n")
		builder.WriteString("}\n")
	}

	return &emittedCode{code: builder.String(), imports: importList(imports)}, nil
}

func (c *memoryPackContext) writeStructDef(
	builder *strings.Builder,
	structName string,
	decl *types.Declaration,
	imports map[string]bool,
) error {
	fmt.Fprintf(builder, "type %s struct {\n", structName)
	usedFieldNames := make(map[string]bool, len(decl.Members)+1)
	if baseDecl := c.baseClassByDecl[decl.QualifiedName()]; baseDecl != nil {
		embedName := c.embeddedStructName(baseDecl)
		usedFieldNames[embedName] = true
		fmt.Fprintf(builder, "\t%s\n", embedName)
	}
	fieldNames := assignMemoryPackFieldNames(decl.Members, usedFieldNames)
	for i, member := range decl.Members {
		goType, memberImports, err := c.mapType(member.Type, decl.Scope())
		if err != nil {
			return fmt.Errorf("member %q has type %q: %w", member.Name, describeType(member.Type), err)
		}
		addImports(imports, memberImports)
		jsonName := member.Name
		if member.HasWireName {
			jsonName = member.WireName
		}
		fmt.Fprintf(builder, "\t%s %s `json:\"%s\"`\n", fieldNames[i], goType, jsonName)
	}
	builder.WriteString("}\n")
	return nil
}

// assignMemoryPackFieldNames maps each C# member name to an exported, collision-free
// Go struct field name. Naturally-exported names are reserved first so leading-underscore
// private [MemoryPackInclude] fields (e.g., "_level") never rename a public "Level" field.
func assignMemoryPackFieldNames(members []types.Member, reserved map[string]bool) []string {
	used := make(map[string]bool, len(reserved)+len(members))
	for k := range reserved {
		used[k] = true
	}
	names := make([]string, len(members))
	needsFallback := make([]bool, len(members))
	for i, member := range members {
		candidate := toExportedName(member.Name)
		if isExportedGoIdentifier(candidate) && !used[candidate] {
			used[candidate] = true
			names[i] = candidate
			continue
		}
		needsFallback[i] = true
	}
	for i, member := range members {
		if !needsFallback[i] {
			continue
		}
		base := normalizeExportedMemoryPackName(member.Name)
		candidate := base
		for suffix := 2; used[candidate]; suffix++ {
			candidate = base + strconv.Itoa(suffix)
		}
		used[candidate] = true
		names[i] = candidate
	}
	return names
}

func isExportedGoIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !unicode.IsUpper(r) {
				return false
			}
			continue
		}
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func normalizeExportedMemoryPackName(raw string) string {
	trimmed := strings.TrimLeft(raw, "_")
	var clean strings.Builder
	for _, r := range trimmed {
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			clean.WriteRune(r)
		}
	}
	s := clean.String()
	if s == "" {
		return "Field"
	}
	runes := []rune(s)
	if unicode.IsLetter(runes[0]) {
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes)
	}
	return "Field" + s
}

func (c *memoryPackContext) emitUnionsFile() (string, error) {
	var builder strings.Builder
	builder.WriteString("func init() {\n")
	builder.WriteString("\tmustRegisterUnion := func(name string, err error) {\n")
	builder.WriteString("\t\tif err != nil {\n")
	builder.WriteString("\t\t\tpanic(fmt.Sprintf(\"register MemoryPack union %s: %v\", name, err))\n")
	builder.WriteString("\t\t}\n")
	builder.WriteString("\t}\n")

	for _, unionDecl := range c.unions {
		concrete := make([]types.MemoryPackUnionSpec, 0, len(unionDecl.MemoryPackUnions))
		for _, member := range unionDecl.MemoryPackUnions {
			if member.IsAbstract {
				continue
			}
			concrete = append(concrete, member)
		}
		if len(concrete) == 0 {
			return "", fmt.Errorf("union %s has no concrete members", unionDecl.QualifiedName())
		}
		fmt.Fprintf(&builder, "\tmustRegisterUnion(%q, memorypack.RegisterUnion[%s](\n", unionDecl.Name, unionDecl.Name)
		for _, member := range concrete {
			fmt.Fprintf(&builder, "\t\tmemorypack.UnionMember{Tag: %d, Value: (*%s)(nil)},\n", member.Tag, member.ClassName)
		}
		builder.WriteString("\t))\n")
	}
	builder.WriteString("}\n")

	return assembleGoFile(c.config.PackageName, c.importAliases, &emittedCode{
		code:    builder.String(),
		imports: []string{"fmt", memoryPackImportPath},
	}), nil
}

func (c *memoryPackContext) emitDecodeFile(roots []string) (string, error) {
	type rootEntry struct {
		fnName  string
		goType  string
		zeroRet string
		decl    *types.Declaration
	}

	seen := make(map[string]bool, len(roots))
	entries := make([]rootEntry, 0, len(roots))
	for _, rootKey := range roots {
		if seen[rootKey] {
			continue
		}
		seen[rootKey] = true
		decl, ok := c.declByKey[rootKey]
		if !ok {
			return "", fmt.Errorf("root type %q not found in generated declarations", rootKey)
		}
		if (decl.IsAbstract || decl.IsInterface) && !c.isUnion(decl) {
			return "", fmt.Errorf("root type %s is an abstract or interface type without [MemoryPackUnion] attributes", decl.QualifiedName())
		}
		fnName := memoryPackDecodeFuncName(decl.Name)
		var goType, zeroRet string
		switch {
		case c.isUnion(decl):
			goType = decl.Name
			zeroRet = "nil"
		case decl.IsStruct, decl.IsEnum:
			goType = decl.Name
			zeroRet = decl.Name + "{}"
			if decl.IsEnum {
				zeroRet = "0"
			}
		case isMemoryPackCollectionDecl(decl):
			goType = decl.Name
			zeroRet = "nil"
		default:
			goType = "*" + decl.Name
			zeroRet = "nil"
		}
		entries = append(entries, rootEntry{
			fnName:  fnName,
			goType:  goType,
			zeroRet: zeroRet,
			decl:    decl,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].fnName < entries[j].fnName
	})

	var builder strings.Builder
	for i, entry := range entries {
		if i > 0 {
			builder.WriteByte('\n')
		}
		fmt.Fprintf(&builder, "// %s decodes a MemoryPack-encoded %s payload, rejecting trailing bytes and non-finite floats.\n", entry.fnName, entry.decl.Name)
		fmt.Fprintf(&builder, "func %s(data []byte) (%s, error) {\n", entry.fnName, entry.goType)
		fmt.Fprintf(&builder, "\tvar out %s\n", entry.goType)
		builder.WriteString("\tr := memorypack.NewReader(data)\n")
		builder.WriteString("\tif err := r.ReadValue(&out); err != nil {\n")
		fmt.Fprintf(&builder, "\t\treturn %s, err\n", entry.zeroRet)
		builder.WriteString("\t}\n")
		builder.WriteString("\tif r.Remaining() != 0 {\n")
		fmt.Fprintf(&builder, "\t\treturn %s, fmt.Errorf(\"trailing %%d unread bytes after decoding %s\", r.Remaining())\n", entry.zeroRet, entry.decl.Name)
		builder.WriteString("\t}\n")
		builder.WriteString("\tif err := validateFiniteFloats(reflect.ValueOf(out)); err != nil {\n")
		fmt.Fprintf(&builder, "\t\treturn %s, err\n", entry.zeroRet)
		builder.WriteString("\t}\n")
		builder.WriteString("\treturn out, nil\n")
		builder.WriteString("}\n")
	}

	builder.WriteString(`
func validateFiniteFloats(v reflect.Value) error {
	if !v.IsValid() {
		return nil
	}
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("non-finite float value: %v", f)
		}
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			return validateFiniteFloats(v.Elem())
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if err := validateFiniteFloats(v.Field(i)); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := validateFiniteFloats(v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			if err := validateFiniteFloats(iter.Key()); err != nil {
				return err
			}
			if err := validateFiniteFloats(iter.Value()); err != nil {
				return err
			}
		}
	}
	return nil
}
`)

	return assembleGoFile(c.config.PackageName, c.importAliases, &emittedCode{
		code:    builder.String(),
		imports: []string{"fmt", "math", "reflect", memoryPackImportPath},
	}), nil
}

func (c *memoryPackContext) mapElement(
	expression types.TypeExpr,
	scope types.Scope,
) (string, []string, error) {
	if expression.Kind == types.TypeNamed && len(expression.Arguments) == 0 {
		if _, isPrimitive := memoryPackPrimitiveTypes[expression.Name]; !isPrimitive && !isGenericTypeParameter(expression.Name) {
			if def, err := c.schema.Resolve(expression.Name, scope, c.namespaceMappings); err == nil {
				if _, mapped := c.namespaceMappings[def.Namespace]; !mapped {
					key := def.QualifiedName()
					if _, selected := c.declByKey[key]; !selected && def.IsMemoryPackOpaque {
						if refBy, usedAsBase := c.baseTypeRefs[key]; usedAsBase {
							return "", nil, fmt.Errorf(
								"abstract or interface type %s has no [MemoryPackUnion] attributes (used as base of %s)",
								key,
								refBy,
							)
						}
						if refBy, usedAsBase := c.schema.SelectedBaseReferrer(key); usedAsBase {
							return "", nil, fmt.Errorf(
								"abstract or interface type %s has no [MemoryPackUnion] attributes (used as base of %s)",
								key,
								refBy,
							)
						}
						if prev, dup := c.packageIdents[def.Name]; dup && prev != key {
							return "", nil, fmt.Errorf("duplicate Go type name %q across %s and %s", def.Name, prev, key)
						}
						lowerFile := strings.ToLower(def.Name + ".go")
						if prev, dup := c.emittedFilesLower[lowerFile]; dup && prev != key {
							return "", nil, fmt.Errorf("case-insensitive Go filename collision %q across %s and %s", def.Name+".go", prev, key)
						}
						c.packageIdents[def.Name] = key
						c.emittedFilesLower[lowerFile] = key
						c.opaqueMarkers[key] = def
						return def.Name, nil, nil
					}
				}
			}
		}
	}
	return c.mapType(expression, scope)
}

func (c *memoryPackContext) mapType(
	expression types.TypeExpr,
	scope types.Scope,
) (string, []string, error) {
	switch expression.Kind {
	case types.TypeNullable:
		if expression.Element == nil {
			return "", nil, fmt.Errorf("map nullable C# type: missing element")
		}
		elementType, imports, err := c.mapType(*expression.Element, scope)
		if err != nil {
			return "", nil, err
		}
		if strings.HasPrefix(elementType, "*") || strings.HasPrefix(elementType, "[]") || strings.HasPrefix(elementType, "map[") {
			return elementType, imports, nil
		}
		return "*" + elementType, imports, nil
	case types.TypeArray:
		if expression.Element == nil {
			return "", nil, fmt.Errorf("map array C# type: missing element")
		}
		elementType, imports, err := c.mapElement(*expression.Element, scope)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elementType, imports, nil
	case types.TypeNamed:
		if len(expression.Arguments) > 0 {
			return c.mapGeneric(expression, scope)
		}
		if goType, ok := memoryPackPrimitiveTypes[expression.Name]; ok {
			return goType, nil, nil
		}
		return c.mapCustom(expression.Name, scope)
	default:
		return "", nil, fmt.Errorf("map C# type: invalid expression kind %d", expression.Kind)
	}
}

func (c *memoryPackContext) mapGeneric(
	expression types.TypeExpr,
	scope types.Scope,
) (string, []string, error) {
	args := expression.Arguments
	switch expression.Name {
	case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection",
		"Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection",
		"HashSet", "ISet":
		if err := requireTypeArguments(expression.Name, args, 1); err != nil {
			return "", nil, err
		}
		elem, imports, err := c.mapElement(args[0], scope)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elem, imports, nil
	case "KeyedCollection":
		if err := requireTypeArguments(expression.Name, args, 2); err != nil {
			return "", nil, err
		}
		elem, imports, err := c.mapElement(args[1], scope)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elem, imports, nil
	case "Dictionary", "IDictionary", "IReadOnlyDictionary":
		if err := requireTypeArguments(expression.Name, args, 2); err != nil {
			return "", nil, err
		}
		var (
			keyType    string
			keyImports []string
			err        error
		)
		if args[0].Kind == types.TypeNamed && len(args[0].Arguments) == 0 && (args[0].Name == "string" || args[0].Name == "System.String") {
			// C# Dictionary keys cannot be null; Go map[string]V matches MemoryPack map encoding.
			keyType = "string"
		} else {
			keyType, keyImports, err = c.mapElement(args[0], scope)
			if err != nil {
				return "", nil, fmt.Errorf("map %s key type: %w", expression.Name, err)
			}
		}
		valType, valImports, err := c.mapElement(args[1], scope)
		if err != nil {
			return "", nil, fmt.Errorf("map %s value type: %w", expression.Name, err)
		}
		return fmt.Sprintf("map[%s]%s", keyType, valType), append(keyImports, valImports...), nil
	case "Nullable", "System.Nullable":
		if err := requireTypeArguments(expression.Name, args, 1); err != nil {
			return "", nil, err
		}
		elem, imports, err := c.mapType(args[0], scope)
		if err != nil {
			return "", nil, err
		}
		if strings.HasPrefix(elem, "*") || strings.HasPrefix(elem, "[]") || strings.HasPrefix(elem, "map[") {
			return elem, imports, nil
		}
		return "*" + elem, imports, nil
	default:
		return "", nil, fmt.Errorf("unsupported generic type %q", describeType(expression))
	}
}

func (c *memoryPackContext) mapCustom(
	name string,
	scope types.Scope,
) (string, []string, error) {
	if isGenericTypeParameter(name) {
		return "", nil, fmt.Errorf("generic type parameter %q cannot be resolved without concrete type", name)
	}
	def, err := c.schema.Resolve(name, scope, c.namespaceMappings)
	if err != nil {
		return "", nil, fmt.Errorf("unresolved type %q: %w", name, err)
	}

	if importPath, mapped := c.namespaceMappings[def.Namespace]; mapped {
		goName := c.importName(importPath) + "." + def.Name
		if !def.IsEnum && !def.IsStruct && !def.IsInterface && !def.IsCollectionSubclass {
			goName = "*" + goName
		}
		return goName, []string{importPath}, nil
	}

	decl, selected := c.declByKey[def.QualifiedName()]
	if !selected {
		return "", nil, fmt.Errorf("unresolved type %s (not in selected schema or --map)", def.QualifiedName())
	}

	switch {
	case decl.IsEnum, decl.IsStruct:
		return decl.Name, nil, nil
	case c.isUnion(decl):
		return decl.Name, nil, nil
	case decl.IsAbstract || decl.IsInterface:
		return "", nil, fmt.Errorf("abstract or interface type %s has no [MemoryPackUnion] attributes", decl.QualifiedName())
	case isMemoryPackCollectionDecl(decl):
		return decl.Name, nil, nil
	default:
		return "*" + decl.Name, nil, nil
	}
}

func (c *memoryPackContext) importName(importPath string) string {
	if alias := c.importAliases[importPath]; alias != "" {
		return alias
	}
	parts := strings.Split(importPath, "/")
	name := parts[len(parts)-1]
	if index := strings.LastIndex(name, "-"); index >= 0 {
		name = name[index+1:]
	}
	return name
}

func isMemoryPackFrameworkBase(name string) bool {
	short := name
	if idx := strings.LastIndexByte(short, '.'); idx >= 0 {
		short = short[idx+1:]
	}
	switch short {
	case "IMemoryPackable", "IMemoryPackFormatterRegister",
		"IComparable", "IEquatable", "ICloneable", "IDisposable",
		"IFormattable", "ISerializable",
		"IEnumerable", "IList", "ICollection", "IDictionary",
		"IReadOnlyList", "IReadOnlyCollection", "IReadOnlyDictionary", "ISet",
		"IObservable", "IObserver", "IProgress":
		return true
	default:
		return false
	}
}

var memoryPackPrimitiveTypes = map[string]string{
	"bool": "bool", "System.Boolean": "bool",
	"byte": "byte", "System.Byte": "byte",
	"sbyte": "int8", "System.SByte": "int8",
	"short": "int16", "System.Int16": "int16",
	"ushort": "uint16", "System.UInt16": "uint16",
	"int": "int32", "System.Int32": "int32",
	"uint": "uint32", "System.UInt32": "uint32",
	"long": "int64", "System.Int64": "int64",
	"ulong": "uint64", "System.UInt64": "uint64",
	"float": "float32", "System.Single": "float32",
	"double": "float64", "System.Double": "float64",
	"char": "uint16", "System.Char": "uint16",
	"string": "*string", "System.String": "*string",
	"UnityEngine.Vector2": "Vector2", "Vector2": "Vector2",
	"UnityEngine.Vector3": "Vector3", "Vector3": "Vector3",
	"UnityEngine.Vector4": "Vector4", "Vector4": "Vector4",
	"UnityEngine.Quaternion": "Quaternion", "Quaternion": "Quaternion",
	"UnityEngine.Color": "Color", "Color": "Color",
}

func getMemoryPackUnityTypesFile(packageName string) string {
	return `package ` + packageName + `

// Unity Engine math types (unmanaged sequential MemoryPack layout).

type Vector2 struct {
	X float32 ` + "`json:\"X\"`" + `
	Y float32 ` + "`json:\"Y\"`" + `
}

func (Vector2) MemoryPackUnmanaged() {}

type Vector3 struct {
	X float32 ` + "`json:\"X\"`" + `
	Y float32 ` + "`json:\"Y\"`" + `
	Z float32 ` + "`json:\"Z\"`" + `
}

func (Vector3) MemoryPackUnmanaged() {}

type Vector4 struct {
	X float32 ` + "`json:\"X\"`" + `
	Y float32 ` + "`json:\"Y\"`" + `
	Z float32 ` + "`json:\"Z\"`" + `
	W float32 ` + "`json:\"W\"`" + `
}

func (Vector4) MemoryPackUnmanaged() {}

type Quaternion struct {
	X float32 ` + "`json:\"X\"`" + `
	Y float32 ` + "`json:\"Y\"`" + `
	Z float32 ` + "`json:\"Z\"`" + `
	W float32 ` + "`json:\"W\"`" + `
}

func (Quaternion) MemoryPackUnmanaged() {}

type Color struct {
	R float32 ` + "`json:\"R\"`" + `
	G float32 ` + "`json:\"G\"`" + `
	B float32 ` + "`json:\"B\"`" + `
	A float32 ` + "`json:\"A\"`" + `
}

func (Color) MemoryPackUnmanaged() {}
`
}

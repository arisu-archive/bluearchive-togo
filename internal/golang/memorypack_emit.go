package golang

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

type decodeRootSig struct {
	goType  string
	zeroRet string
}

type decodeRootEntry struct {
	fnName  string
	goType  string
	zeroRet string
	decl    *schema.Declaration
}

const validateFiniteFloatsCode = `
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
`

func (c *memoryPackContext) emitDeclaration(decl *schema.Declaration) (string, error) {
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

func (c *memoryPackContext) emitCollectionType(decl *schema.Declaration) (*emittedCode, error) {
	var elemExpr csharp.TypeExpr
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

func (c *memoryPackContext) emitOpaqueMarkerFile(def *schema.TypeDefinition) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s interface {\n", def.Name)
	fmt.Fprintf(&builder, "\tis%s()\n", def.Name)
	builder.WriteString("}\n")
	return assembleGoFile(c.config.PackageName, c.importAliases, &emittedCode{
		code: builder.String(),
	})
}

func (c *memoryPackContext) emitUnionDecl(decl *schema.Declaration) (*emittedCode, error) {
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

func (c *memoryPackContext) emitStructOrClass(decl *schema.Declaration) (*emittedCode, error) {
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
		writeUnionMemberMethods(&builder, decl.Name, unions)
		imports[stdImportJSON] = true
	}

	return &emittedCode{code: builder.String(), imports: importList(imports)}, nil
}

func writeUnionMemberMethods(builder *strings.Builder, declName string, unions []*schema.Declaration) {
	for _, unionDecl := range unions {
		fmt.Fprintf(builder, "\nfunc (*%s) is%s() {}\n", declName, unionDecl.Name)
	}
	fmt.Fprintf(builder, "\nfunc (v %s) MarshalJSON() ([]byte, error) {\n", declName)
	fmt.Fprintf(builder, "\ttype alias %s\n", declName)
	builder.WriteString("\treturn json.Marshal(struct {\n")
	builder.WriteString("\t\tMemoryPackJSONType string `json:\"$type\"`\n")
	builder.WriteString("\t\talias\n")
	builder.WriteString("\t}{\n")
	fmt.Fprintf(builder, "\t\tMemoryPackJSONType: %q,\n", declName)
	builder.WriteString("\t\talias:              alias(v),\n")
	builder.WriteString("\t})\n")
	builder.WriteString("}\n")
}

func (c *memoryPackContext) writeStructDef(
	builder *strings.Builder,
	structName string,
	decl *schema.Declaration,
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
			return fmt.Errorf("member %q has type %q: %w", member.Name, member.Type.String(), err)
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
func assignMemoryPackFieldNames(members []schema.Member, reserved map[string]bool) []string {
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
		concrete := make([]schema.MemoryPackUnionSpec, 0, len(unionDecl.MemoryPackUnions))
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
		imports: []string{stdImportFmt, memoryPackImportPath},
	}), nil
}

func (c *memoryPackContext) emitDecodeFile(roots []string) (string, error) {
	entries, err := c.buildDecodeRootEntries(roots)
	if err != nil {
		return "", err
	}

	var builder strings.Builder
	for i, entry := range entries {
		if i > 0 {
			builder.WriteByte('\n')
		}
		writeDecodeFunction(&builder, entry)
	}
	builder.WriteString(validateFiniteFloatsCode)

	return assembleGoFile(c.config.PackageName, c.importAliases, &emittedCode{
		code:    builder.String(),
		imports: []string{stdImportFmt, "math", "reflect", memoryPackImportPath},
	}), nil
}

func (c *memoryPackContext) buildDecodeRootEntries(roots []string) ([]decodeRootEntry, error) {
	seen := make(map[string]bool, len(roots))
	entries := make([]decodeRootEntry, 0, len(roots))
	for _, rootKey := range roots {
		if seen[rootKey] {
			continue
		}
		seen[rootKey] = true
		decl, ok := c.declByKey[rootKey]
		if !ok {
			return nil, fmt.Errorf("root type %q not found in generated declarations", rootKey)
		}
		if (decl.IsAbstract || decl.IsInterface) && !c.isUnion(decl) {
			return nil, fmt.Errorf("root type %s is an abstract or interface type without [MemoryPackUnion] attributes", decl.QualifiedName())
		}
		sig := c.decodeRootSignature(decl)
		entries = append(entries, decodeRootEntry{
			fnName:  memoryPackDecodeFuncName(decl.Name),
			goType:  sig.goType,
			zeroRet: sig.zeroRet,
			decl:    decl,
		})
	}
	slices.SortFunc(entries, func(a, b decodeRootEntry) int {
		return cmp.Compare(a.fnName, b.fnName)
	})
	return entries, nil
}

func (c *memoryPackContext) decodeRootSignature(decl *schema.Declaration) decodeRootSig {
	switch {
	case c.isUnion(decl), isMemoryPackCollectionDecl(decl):
		return decodeRootSig{goType: decl.Name, zeroRet: goLiteralNil}
	case decl.IsEnum:
		return decodeRootSig{goType: decl.Name, zeroRet: "0"}
	case decl.IsStruct:
		return decodeRootSig{goType: decl.Name, zeroRet: decl.Name + "{}"}
	default:
		return decodeRootSig{goType: "*" + decl.Name, zeroRet: goLiteralNil}
	}
}

func writeDecodeFunction(builder *strings.Builder, entry decodeRootEntry) {
	fmt.Fprintf(builder, "// %s decodes a MemoryPack-encoded %s payload, rejecting trailing bytes and non-finite floats.\n", entry.fnName, entry.decl.Name)
	fmt.Fprintf(builder, "func %s(data []byte) (%s, error) {\n", entry.fnName, entry.goType)
	fmt.Fprintf(builder, "\tvar out %s\n", entry.goType)
	builder.WriteString("\tr := memorypack.NewReader(data)\n")
	builder.WriteString("\tif err := r.ReadValue(&out); err != nil {\n")
	fmt.Fprintf(builder, "\t\treturn %s, err\n", entry.zeroRet)
	builder.WriteString("\t}\n")
	builder.WriteString("\tif r.Remaining() != 0 {\n")
	fmt.Fprintf(builder, "\t\treturn %s, fmt.Errorf(\"trailing %%d unread bytes after decoding %s\", r.Remaining())\n", entry.zeroRet, entry.decl.Name)
	builder.WriteString("\t}\n")
	builder.WriteString("\tif err := validateFiniteFloats(reflect.ValueOf(out)); err != nil {\n")
	fmt.Fprintf(builder, "\t\treturn %s, err\n", entry.zeroRet)
	builder.WriteString("\t}\n")
	builder.WriteString("\treturn out, nil\n")
	builder.WriteString("}\n")
}

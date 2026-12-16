package golang

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

func emitIntEnum(declaration *types.Declaration) (*emittedCode, error) {
	return emitIntEnumWithBaseType(declaration, goLegacyEnumUnderlyingType(declaration))
}

func emitMemoryPackEnum(declaration *types.Declaration) (*emittedCode, error) {
	return emitIntEnumWithBaseType(declaration, goMemoryPackEnumUnderlyingType(declaration))
}

func emitIntEnumWithBaseType(declaration *types.Declaration, baseType string) (*emittedCode, error) {
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s %s\n", declaration.Name, baseType)
	if len(declaration.EnumValues) == 0 {
		return &emittedCode{code: builder.String()}, nil
	}
	builder.WriteString("\nconst (\n")
	nextValue := big.NewInt(0)
	one := big.NewInt(1)
	known := make(map[string]*big.Int, len(declaration.EnumValues))
	for _, enumValue := range declaration.EnumValues {
		var parsed *big.Int
		if strings.TrimSpace(enumValue.Value) != "" {
			var err error
			parsed, err = evalEnumValueExpr(enumValue.Value, known)
			if err != nil {
				return nil, fmt.Errorf(
					"enum %s member %s value %q is not an integer literal",
					declaration.Name,
					enumValue.Name,
					enumValue.Value,
				)
			}
			nextValue = new(big.Int).Set(parsed)
		} else {
			parsed = new(big.Int).Set(nextValue)
		}
		known[enumValue.Name] = new(big.Int).Set(parsed)
		nextValue = new(big.Int).Add(parsed, one)
		fmt.Fprintf(
			&builder,
			"\t%s_%s %s = %s\n",
			declaration.Name,
			enumValue.Name,
			declaration.Name,
			parsed.String(),
		)
	}
	builder.WriteString(")\n")
	return &emittedCode{code: builder.String()}, nil
}

// goLegacyEnumUnderlyingType preserves legacy --target go enum underlying types
// (defaulting to int32 unless an explicit BaseTypes entry was manually supplied).
func goLegacyEnumUnderlyingType(declaration *types.Declaration) string {
	if len(declaration.BaseTypes) > 0 && declaration.BaseTypes[0].Kind == types.TypeNamed {
		switch declaration.BaseTypes[0].Name {
		case "byte":
			return "byte"
		case "short":
			return "int16"
		case "int":
			return "int32"
		case "long":
			return "int64"
		}
	}
	return "int32"
}

// goMemoryPackEnumUnderlyingType maps C# enum underlying integral types to exact
// fixed-width Go wire types for go-memorypack.
func goMemoryPackEnumUnderlyingType(declaration *types.Declaration) string {
	raw := strings.TrimSpace(declaration.EnumUnderlyingType)
	if raw == "" && len(declaration.BaseTypes) > 0 && declaration.BaseTypes[0].Kind == types.TypeNamed {
		raw = declaration.BaseTypes[0].Name
	}
	switch raw {
	case "byte", "System.Byte":
		return "byte"
	case "sbyte", "System.SByte":
		return "int8"
	case "short", "System.Int16":
		return "int16"
	case "ushort", "System.UInt16":
		return "uint16"
	case "int", "System.Int32", "":
		return "int32"
	case "uint", "System.UInt32":
		return "uint32"
	case "long", "System.Int64":
		return "int64"
	case "ulong", "System.UInt64":
		return "uint64"
	default:
		return "int32"
	}
}

func evalEnumValueExpr(raw string, known map[string]*big.Int) (*big.Int, error) {
	trimmed := strings.TrimSpace(raw)
	if literal, err := types.ParseLiteral(trimmed); err == nil && literal.Kind == types.LiteralInteger {
		if val, ok := new(big.Int).SetString(literal.Value, 10); ok {
			return val, nil
		}
	}
	if prev, ok := known[trimmed]; ok {
		return new(big.Int).Set(prev), nil
	}
	// Support bitwise OR expressions (e.g., "Read | Write" or "1 << 0 | 1 << 1").
	if strings.Contains(trimmed, "|") {
		acc := big.NewInt(0)
		for _, part := range strings.Split(trimmed, "|") {
			v, err := evalEnumValueExpr(part, known)
			if err != nil {
				return nil, err
			}
			acc.Or(acc, v)
		}
		return acc, nil
	}
	// Support left shift expressions (e.g., "1 << 3").
	if left, right, ok := strings.Cut(trimmed, "<<"); ok {
		lv, err := evalEnumValueExpr(left, known)
		if err != nil {
			return nil, err
		}
		rv, err := evalEnumValueExpr(right, known)
		if err != nil || rv.Sign() < 0 || !rv.IsUint64() || rv.Uint64() > 63 {
			return nil, fmt.Errorf("invalid shift count %q", right)
		}
		return new(big.Int).Lsh(lv, uint(rv.Uint64())), nil
	}
	return nil, fmt.Errorf("unsupported enum value %q", raw)
}

func (e *schemaEmitter) emitCollection(declaration *types.Declaration) (*emittedCode, error) {
	base, ok := collectionBase(declaration)
	if !ok {
		return nil, fmt.Errorf("declaration %q has no collection base", declaration.QualifiedName())
	}
	sliceType, imports, err := e.mapper.mapType(base, declaration.Namespace, declaration.Name)
	if err != nil {
		return nil, fmt.Errorf("map collection base: %w", err)
	}
	if len(declaration.Members) == 0 {
		return &emittedCode{
			code:    fmt.Sprintf("type %s = %s\n", declaration.Name, sliceType),
			imports: imports,
		}, nil
	}

	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s struct {\n", declaration.Name)
	fmt.Fprintf(&builder, "\tItems %s `json:\"-\"`\n", sliceType)
	allImports := make(map[string]bool)
	addImports(allImports, imports)
	for _, member := range declaration.Members {
		goType, memberImports, mapErr := e.mapper.mapType(member.Type, declaration.Namespace, declaration.Name)
		if mapErr != nil {
			return nil, fmt.Errorf("map member %q: %w", member.Name, mapErr)
		}
		addImports(allImports, memberImports)
		fmt.Fprintf(
			&builder,
			"\t%s %s `json:\"%s,omitempty\"`\n",
			toExportedName(member.Name),
			goType,
			memberWireName(member),
		)
	}
	builder.WriteString("}\n")
	return &emittedCode{code: builder.String(), imports: importList(allImports)}, nil
}

func (e *schemaEmitter) emitKeyedCollection(declaration *types.Declaration) (*emittedCode, error) {
	base, ok := keyedCollectionBase(declaration)
	if !ok {
		return nil, fmt.Errorf("declaration %q has no keyed collection base", declaration.QualifiedName())
	}
	sliceType, imports, err := e.mapper.mapType(base, declaration.Namespace, declaration.Name)
	if err != nil {
		return nil, fmt.Errorf("map keyed collection base: %w", err)
	}
	valueType, ok := strings.CutPrefix(sliceType, "[]")
	if !ok || valueType == "" {
		return nil, fmt.Errorf("mapped keyed collection base %q is not a slice", sliceType)
	}
	if len(declaration.Members) == 0 {
		return &emittedCode{
			code:    fmt.Sprintf("type %s %s\n", declaration.Name, sliceType),
			imports: imports,
		}, nil
	}

	itemName := declaration.Name + "Item"
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s struct {\n", itemName)
	fmt.Fprintf(&builder, "\t%s\n", strings.TrimPrefix(valueType, "*"))
	allImports := make(map[string]bool)
	addImports(allImports, imports)
	for _, member := range declaration.Members {
		goType, memberImports, mapErr := e.mapper.mapType(member.Type, declaration.Namespace, declaration.Name)
		if mapErr != nil {
			return nil, fmt.Errorf("map member %q: %w", member.Name, mapErr)
		}
		addImports(allImports, memberImports)
		fmt.Fprintf(&builder, "\t%s %s\n", toExportedName(member.Name), goType)
	}
	builder.WriteString("}\n\n")
	itemType := itemName
	if strings.HasPrefix(valueType, "*") {
		itemType = "*" + itemName
	}
	fmt.Fprintf(&builder, "type %s []%s\n", declaration.Name, itemType)
	return &emittedCode{code: builder.String(), imports: importList(allImports)}, nil
}

func collectionBase(declaration *types.Declaration) (types.TypeExpr, bool) {
	for _, base := range declaration.BaseTypes {
		if base.Kind != types.TypeNamed {
			continue
		}
		switch base.Name {
		case "Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
			return base, true
		}
	}
	return types.TypeExpr{}, false
}

func keyedCollectionBase(declaration *types.Declaration) (types.TypeExpr, bool) {
	for _, base := range declaration.BaseTypes {
		if base.Kind == types.TypeNamed && base.Name == "KeyedCollection" {
			return base, true
		}
	}
	return types.TypeExpr{}, false
}

func memberWireName(member types.Member) string {
	if member.HasWireName {
		return member.WireName
	}
	return member.Name
}

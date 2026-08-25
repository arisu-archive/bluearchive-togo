package golang

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

func emitIntEnum(declaration *types.Declaration) (*emittedCode, error) {
	baseType := "int32"
	if len(declaration.BaseTypes) > 0 && declaration.BaseTypes[0].Kind == types.TypeNamed {
		switch declaration.BaseTypes[0].Name {
		case "byte":
			baseType = "byte"
		case "short":
			baseType = "int16"
		case "int":
			baseType = "int32"
		case "long":
			baseType = "int64"
		}
	}

	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s %s\n", declaration.Name, baseType)
	if len(declaration.EnumValues) == 0 {
		return &emittedCode{code: builder.String()}, nil
	}
	builder.WriteString("\nconst (\n")
	nextValue := big.NewInt(0)
	one := big.NewInt(1)
	for _, enumValue := range declaration.EnumValues {
		value := nextValue.String()
		if strings.TrimSpace(enumValue.Value) != "" {
			literal, err := types.ParseLiteral(enumValue.Value)
			if err != nil || literal.Kind != types.LiteralInteger {
				return nil, fmt.Errorf(
					"enum %s member %s value %q is not an integer literal",
					declaration.Name,
					enumValue.Name,
					enumValue.Value,
				)
			}
			value = literal.Value
			explicit, ok := new(big.Int).SetString(value, 10)
			if !ok {
				return nil, fmt.Errorf("enum %s member %s value %q is invalid", declaration.Name, enumValue.Name, value)
			}
			nextValue = explicit
		}
		nextValue = new(big.Int).Add(nextValue, one)
		fmt.Fprintf(
			&builder,
			"\t%s_%s %s = %s\n",
			declaration.Name,
			enumValue.Name,
			declaration.Name,
			value,
		)
	}
	builder.WriteString(")\n")
	return &emittedCode{code: builder.String()}, nil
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

package golang

import (
	"errors"
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

type structEmitter struct {
	mapper    *schemaMapper
	omitEmpty bool
	omitZero  bool
}

func (e *structEmitter) emit(declaration *types.Declaration) (*emittedCode, error) {
	if len(declaration.Members) == 0 && len(declaration.BaseTypes) == 0 {
		return &emittedCode{}, nil
	}

	var builder strings.Builder
	imports := make(map[string]bool)
	var defaults []defaultedField
	var wrappers []string

	fmt.Fprintf(&builder, "type %s struct {\n", declaration.Name)
	for _, base := range declaration.BaseTypes {
		goType, baseImports, err := e.mapper.mapType(base, declaration.Namespace, declaration.Name)
		if err != nil {
			continue
		}
		if definition, err := e.mapper.lookup(base, declaration.Namespace); err == nil &&
			definition.IsInterface && !definition.HasSerializableMembers {
			continue
		}
		goType = strings.TrimPrefix(goType, "*")
		if shouldSkipBaseType(goType) {
			continue
		}
		addImports(imports, baseImports)
		fmt.Fprintf(&builder, "\t%s\n", goType)
	}

	for _, member := range declaration.Members {
		spec, hasConverter := converterCatalog[member.Converter]
		if member.Converter != types.ConverterNone && !hasConverter {
			return nil, fmt.Errorf(
				"in declaration %q, member %q has unsupported converter kind %d",
				declaration.QualifiedName(),
				member.Name,
				member.Converter,
			)
		}
		goType, memberImports, err := e.mapper.mapType(member.Type, declaration.Namespace, declaration.Name)
		if err != nil {
			if errors.Is(err, errEmptyInterface) {
				continue
			}
			return nil, fmt.Errorf(
				"in declaration %q, member %q has type %q: %w",
				declaration.QualifiedName(),
				member.Name,
				describeType(member.Type),
				err,
			)
		}
		if e.mapper.isAbstract(member.Type, declaration.Namespace) {
			if member.Converter == types.ConverterNone {
				continue
			}
			if !hasConverter || spec.wrap == nil {
				continue
			}
		}
		if member.Converter == types.ConverterStringEnum {
			goType = "string"
		} else {
			addImports(imports, memberImports)
		}
		fieldName := toExportedName(member.Name)
		jsonName := ""
		if member.HasWireName {
			jsonName = member.WireName
		}

		literal := member.Default
		if literal == nil && !member.AlwaysInclude {
			literal = e.stringEnumDefault(member, declaration.Namespace)
		}
		if literal != nil && !member.AlwaysInclude {
			if literal.Kind == types.LiteralNull {
				fmt.Fprintf(
					&builder,
					"\t%s %s%s\n",
					fieldName,
					goType,
					buildExplicitJSONTag(jsonName, []string{"omitzero"}),
				)
				continue
			}
			goLiteral, literalImports, err := mapLiteralToGo(*literal, e.mapper, declaration.Namespace)
			if err != nil {
				return nil, fmt.Errorf("in declaration %q, member %q default: %w", declaration.QualifiedName(), member.Name, err)
			}
			addImports(imports, literalImports)
			defaults = append(defaults, defaultedField{
				structName: declaration.Name,
				fieldName:  fieldName,
				goType:     goType,
				goLiteral:  goLiteral,
			})
			fmt.Fprintf(
				&builder,
				"\t%s %s%s\n",
				fieldName,
				wrapperTypeName(declaration.Name, fieldName),
				buildExplicitJSONTag(jsonName, []string{"omitzero"}),
			)
			continue
		}

		if member.Converter != types.ConverterNone && member.Converter != types.ConverterStringEnum {
			if hasConverter && spec.wrap != nil {
				isPointer := strings.HasPrefix(goType, "*")
				wrapper, result, err := spec.wrap(
					declaration.Name+fieldName,
					strings.TrimPrefix(goType, "*"),
				)
				if err != nil {
					return nil, fmt.Errorf("in declaration %q, member %q: %w", declaration.QualifiedName(), member.Name, err)
				}
				if result != nil && result.code != "" {
					wrappers = append(wrappers, result.code)
				}
				if result != nil {
					addImports(imports, result.imports)
				}
				goType = wrapper
				if isPointer {
					goType = "*" + goType
				}
			}
		}

		tag := buildJSONTag(
			jsonName,
			e.mapper.shouldApplyOmit(member.Type, declaration.Namespace),
			goType,
			member.AlwaysInclude,
			member.OmitNull || member.OmitDefault,
			e.omitEmpty,
			e.omitZero,
		)
		fmt.Fprintf(&builder, "\t%s %s%s\n", fieldName, goType, tag)
	}
	builder.WriteString("}\n")

	for _, field := range defaults {
		builder.WriteByte('\n')
		builder.WriteString(emitDefaultWrapper(field))
	}
	if len(defaults) > 0 {
		builder.WriteByte('\n')
		builder.WriteString(emitUnmarshalJSON(declaration.Name, defaults))
		imports["encoding/json"] = true
		imports["fmt"] = true
	}
	for _, wrapper := range wrappers {
		builder.WriteByte('\n')
		builder.WriteString(wrapper)
	}

	return &emittedCode{code: builder.String(), imports: importList(imports)}, nil
}

func (e *structEmitter) stringEnumDefault(member types.Member, namespace string) *types.Literal {
	definition, err := e.mapper.lookup(member.Type, namespace)
	if err != nil || !definition.IsEnum || len(definition.EnumValues) == 0 {
		return nil
	}
	if member.Converter != types.ConverterStringEnum && definition.Converter != types.ConverterStringEnum {
		return nil
	}
	return &types.Literal{Kind: types.LiteralString, Value: definition.EnumValues[0].Name}
}

func buildJSONTag(
	jsonName string,
	applyOmit bool,
	goType string,
	forceInclude bool,
	forceOmit bool,
	omitEmpty bool,
	omitZero bool,
) string {
	if forceInclude {
		return buildExplicitJSONTag(jsonName, nil)
	}
	wantEmpty := applyOmit && omitEmpty
	wantZero := applyOmit && omitZero
	if forceOmit && !wantEmpty && !wantZero {
		wantEmpty = true
	}
	if wantEmpty && !wantZero && isOmitEmptyNoOpType(goType) {
		wantEmpty = false
		wantZero = true
	}
	if jsonName == "" && !wantEmpty && !wantZero {
		return ""
	}
	var flags []string
	if wantEmpty {
		flags = append(flags, "omitempty")
	}
	if wantZero {
		flags = append(flags, "omitzero")
	}
	return buildExplicitJSONTag(jsonName, flags)
}

func addImports(destination map[string]bool, imports []string) {
	for _, path := range imports {
		destination[path] = true
	}
}

func importList(imports map[string]bool) []string {
	result := make([]string, 0, len(imports))
	for path := range imports {
		result = append(result, path)
	}
	return result
}

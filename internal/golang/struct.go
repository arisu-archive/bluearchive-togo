package golang

import (
	"errors"
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

type structEmitter struct {
	mapper    *schemaMapper
	omitEmpty bool
	omitZero  bool
}

type structEmitState struct {
	builder  strings.Builder
	imports  map[string]bool
	defaults []defaultedField
	wrappers []string
}

type resolvedMemberType struct {
	goType  string
	imports []string
	skip    bool
}

type jsonTagOptions struct {
	jsonName     string
	goType       string
	applyOmit    bool
	forceInclude bool
	forceOmit    bool
	omitEmpty    bool
	omitZero     bool
}

func (e *structEmitter) emit(declaration *schema.Declaration) (*emittedCode, error) {
	if len(declaration.Members) == 0 && len(declaration.BaseTypes) == 0 {
		return &emittedCode{}, nil
	}

	state := &structEmitState{
		imports: make(map[string]bool),
	}

	fmt.Fprintf(&state.builder, "type %s struct {\n", declaration.Name)
	e.writeBaseTypes(declaration, state)

	for _, member := range declaration.Members {
		if err := e.emitMember(declaration, member, state); err != nil {
			return nil, err
		}
	}
	state.builder.WriteString("}\n")

	for _, field := range state.defaults {
		state.builder.WriteByte('\n')
		state.builder.WriteString(emitDefaultWrapper(field))
	}
	if len(state.defaults) > 0 {
		state.builder.WriteByte('\n')
		state.builder.WriteString(emitUnmarshalJSON(declaration.Name, state.defaults))
		state.imports[stdImportJSON] = true
		state.imports[stdImportFmt] = true
	}
	for _, wrapper := range state.wrappers {
		state.builder.WriteByte('\n')
		state.builder.WriteString(wrapper)
	}

	return &emittedCode{code: state.builder.String(), imports: importList(state.imports)}, nil
}

func (e *structEmitter) writeBaseTypes(declaration *schema.Declaration, state *structEmitState) {
	for _, base := range declaration.BaseTypes {
		goType, baseImports, err := e.mapper.mapType(base, declaration.Scope())
		if err != nil {
			continue
		}
		if definition, err := e.mapper.lookup(base, declaration.Scope()); err == nil &&
			definition.IsInterface && !definition.HasSerializableMembers {
			continue
		}
		goType = strings.TrimPrefix(goType, "*")
		if shouldSkipBaseType(goType) {
			continue
		}
		addImports(state.imports, baseImports)
		fmt.Fprintf(&state.builder, "\t%s\n", goType)
	}
}

func (e *structEmitter) emitMember(
	declaration *schema.Declaration,
	member schema.Member,
	state *structEmitState,
) error {
	spec, hasConverter := converterCatalog[member.Converter]
	if member.Converter != schema.ConverterNone && !hasConverter {
		return fmt.Errorf(
			"in declaration %q, member %q has unsupported converter kind %d",
			declaration.QualifiedName(),
			member.Name,
			member.Converter,
		)
	}

	resolved, err := e.resolveMemberGoType(declaration, member, spec, hasConverter)
	if err != nil || resolved.skip {
		return err
	}

	goType := resolved.goType
	if member.Converter == schema.ConverterStringEnum {
		goType = goTypeString
	} else {
		addImports(state.imports, resolved.imports)
	}

	if handled, defaultErr := e.tryEmitDefaultedMember(declaration, member, goType, state); defaultErr != nil || handled {
		return defaultErr
	}

	goType, err = e.applyMemberConverter(declaration, member, goType, state)
	if err != nil {
		return err
	}

	fieldName := toExportedName(member.Name)
	jsonName := ""
	if member.HasWireName {
		jsonName = member.WireName
	}
	tag := buildJSONTag(jsonTagOptions{
		jsonName:     jsonName,
		goType:       goType,
		applyOmit:    e.mapper.shouldApplyOmit(member.Type, declaration.Scope()),
		forceInclude: member.AlwaysInclude,
		forceOmit:    member.OmitNull || member.OmitDefault,
		omitEmpty:    e.omitEmpty,
		omitZero:     e.omitZero,
	})
	fmt.Fprintf(&state.builder, "\t%s %s%s\n", fieldName, goType, tag)
	return nil
}

func (e *structEmitter) resolveMemberGoType(
	declaration *schema.Declaration,
	member schema.Member,
	spec converterSpec,
	hasConverter bool,
) (resolvedMemberType, error) {
	goType, memberImports, err := e.mapper.mapType(member.Type, declaration.Scope())
	if err != nil {
		if errors.Is(err, errEmptyInterface) {
			return resolvedMemberType{skip: true}, nil
		}
		return resolvedMemberType{}, fmt.Errorf(
			"in declaration %q, member %q has type %q: %w",
			declaration.QualifiedName(),
			member.Name,
			member.Type.String(),
			err,
		)
	}
	if e.mapper.isAbstract(member.Type, declaration.Scope()) {
		if member.Converter == schema.ConverterNone || !hasConverter || spec.wrap == nil {
			return resolvedMemberType{skip: true}, nil
		}
	}
	return resolvedMemberType{goType: goType, imports: memberImports}, nil
}

func (e *structEmitter) tryEmitDefaultedMember(
	declaration *schema.Declaration,
	member schema.Member,
	goType string,
	state *structEmitState,
) (bool, error) {
	literal := member.Default
	if literal == nil && !member.AlwaysInclude {
		literal = e.stringEnumDefault(member, declaration.Scope())
	}
	if literal == nil || member.AlwaysInclude {
		return false, nil
	}

	fieldName := toExportedName(member.Name)
	jsonName := ""
	if member.HasWireName {
		jsonName = member.WireName
	}

	if literal.Kind == csharp.LiteralNull {
		fmt.Fprintf(
			&state.builder,
			"\t%s %s%s\n",
			fieldName,
			goType,
			buildExplicitJSONTag(jsonName, []string{"omitzero"}),
		)
		return true, nil
	}

	goLiteral, literalImports, err := mapLiteralToGo(*literal, e.mapper, declaration.Scope())
	if err != nil {
		return false, fmt.Errorf("in declaration %q, member %q default: %w", declaration.QualifiedName(), member.Name, err)
	}
	addImports(state.imports, literalImports)
	state.defaults = append(state.defaults, defaultedField{
		structName: declaration.Name,
		fieldName:  fieldName,
		goType:     goType,
		goLiteral:  goLiteral,
	})
	fmt.Fprintf(
		&state.builder,
		"\t%s %s%s\n",
		fieldName,
		wrapperTypeName(declaration.Name, fieldName),
		buildExplicitJSONTag(jsonName, []string{"omitzero"}),
	)
	return true, nil
}

func (*structEmitter) applyMemberConverter(
	declaration *schema.Declaration,
	member schema.Member,
	goType string,
	state *structEmitState,
) (string, error) {
	if member.Converter == schema.ConverterNone || member.Converter == schema.ConverterStringEnum {
		return goType, nil
	}
	spec, hasConverter := converterCatalog[member.Converter]
	if !hasConverter || spec.wrap == nil {
		return goType, nil
	}

	fieldName := toExportedName(member.Name)
	isPointer := strings.HasPrefix(goType, "*")
	wrapper, result, err := spec.wrap(
		declaration.Name+fieldName,
		strings.TrimPrefix(goType, "*"),
	)
	if err != nil {
		return "", fmt.Errorf("in declaration %q, member %q: %w", declaration.QualifiedName(), member.Name, err)
	}
	if result != nil && result.code != "" {
		state.wrappers = append(state.wrappers, result.code)
	}
	if result != nil {
		addImports(state.imports, result.imports)
	}
	if isPointer {
		return "*" + wrapper, nil
	}
	return wrapper, nil
}

func (e *structEmitter) stringEnumDefault(member schema.Member, scope csharp.Scope) *csharp.Literal {
	definition, err := e.mapper.lookup(member.Type, scope)
	if err != nil || !definition.IsEnum || len(definition.EnumValues) == 0 {
		return nil
	}
	if member.Converter != schema.ConverterStringEnum && definition.Converter != schema.ConverterStringEnum {
		return nil
	}
	return &csharp.Literal{Kind: csharp.LiteralString, Value: definition.EnumValues[0].Name}
}

func buildJSONTag(opts jsonTagOptions) string {
	if opts.forceInclude {
		return buildExplicitJSONTag(opts.jsonName, nil)
	}
	wantEmpty := opts.applyOmit && opts.omitEmpty
	wantZero := opts.applyOmit && opts.omitZero
	if opts.forceOmit && !wantEmpty && !wantZero {
		wantEmpty = true
	}
	if wantEmpty && !wantZero && isOmitEmptyNoOpType(opts.goType) {
		wantEmpty = false
		wantZero = true
	}
	if opts.jsonName == "" && !wantEmpty && !wantZero {
		return ""
	}
	var flags []string
	if wantEmpty {
		flags = append(flags, "omitempty")
	}
	if wantZero {
		flags = append(flags, "omitzero")
	}
	return buildExplicitJSONTag(opts.jsonName, flags)
}

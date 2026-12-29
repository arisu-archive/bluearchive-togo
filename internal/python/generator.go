// Package python generates deterministic Pydantic models from normalized schemas.
package python

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/artifact"
	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"

	_ "embed"
)

// Generator renders a normalized schema as a Python module.
type Generator struct{}

type modelEmitter struct {
	schema              *schema.Schema
	mapper              *Mapper
	selected            map[string]bool
	tbgWrapperAvailable bool
}

type renderedField struct {
	expression string
	mappedType string
	imports    []string
}

type renderedModule struct {
	rendered []string
	models   []string
	exported []string
	imports  map[string]bool
}

var (
	//go:embed preamble.py
	archiveModelPreambleRaw string

	errNilSchema = errors.New("generate Python models: schema is nil")
)

// New returns a Python generator.
func New() *Generator { return &Generator{} }

// Name returns the target identifier used by converter orchestration.
func (*Generator) Name() string { return "python" }

// Generate returns deterministic models.py and __init__.py artifacts.
func (*Generator) Generate(s *schema.Schema) ([]artifact.Artifact, error) {
	if s == nil {
		return nil, errNilSchema
	}
	mapper := NewMapper(s)
	models, exported, err := generateModels(s.Declarations, s, mapper)
	if err != nil {
		return nil, err
	}
	initSource := generateInit(exported)
	return []artifact.Artifact{
		{Path: "models.py", Content: []byte(models)},
		{Path: "__init__.py", Content: []byte(initSource)},
	}, nil
}

func generateInit(exported []string) string {
	ordered := slices.Clone(exported)
	slices.Sort(ordered)
	if len(ordered) == 0 {
		return "__all__ = []\n"
	}
	quoted := make([]string, len(ordered))
	for i, name := range ordered {
		quoted[i] = strconv.Quote(name)
	}
	return "from .models import " + strings.Join(ordered, ", ") + "\n\n__all__ = [" + strings.Join(quoted, ", ") + "]\n"
}

func generateModels(
	declarations []*schema.Declaration,
	s *schema.Schema,
	mapper *Mapper,
) (string, []string, error) {
	selected, err := validatePythonDeclarations(declarations)
	if err != nil {
		return "", nil, err
	}
	polymorphic, err := selectedTBGEncounterPoly(declarations)
	if err != nil {
		return "", nil, err
	}

	emitter := &modelEmitter{
		schema:              s,
		mapper:              mapper,
		selected:            selected,
		tbgWrapperAvailable: polymorphic.Handled,
	}
	mod, err := emitter.renderAll(declarations, polymorphic)
	if err != nil {
		return "", nil, err
	}
	return assembleModelsSource(mod), mod.exported, nil
}

func validatePythonDeclarations(declarations []*schema.Declaration) (map[string]bool, error) {
	selected := make(map[string]bool, len(declarations))
	exportedByName := make(map[string]string, len(declarations))
	for i, declaration := range declarations {
		if declaration == nil {
			return nil, fmt.Errorf("generate Python models: declaration at index %d is nil", i)
		}
		qualified := declaration.QualifiedName()
		selected[qualified] = true
		if !isPythonDeclarationIdentifier(declaration.Name) {
			return nil, fmt.Errorf("generated class %s has invalid Python declaration identifier %q", qualified, declaration.Name)
		}
		if isReservedModuleBinding(declaration.Name) {
			return nil, fmt.Errorf("generated class %s conflicts with reserved Python module binding %q", qualified, declaration.Name)
		}
		if previous, exists := exportedByName[declaration.Name]; exists {
			return nil, fmt.Errorf("duplicate exported class name %q: %s and %s", declaration.Name, previous, qualified)
		}
		exportedByName[declaration.Name] = qualified
	}
	return selected, nil
}

func (e *modelEmitter) renderAll(declarations []*schema.Declaration, polymorphic specialResult) (*renderedModule, error) {
	mod := &renderedModule{
		rendered: make([]string, 0, len(declarations)+1),
		models:   make([]string, 0, len(declarations)+1),
		exported: make([]string, 0, len(declarations)+1),
		imports:  make(map[string]bool),
	}
	for _, declaration := range declarations {
		if err := e.renderOne(declaration, mod); err != nil {
			return nil, err
		}
	}
	if polymorphic.Handled {
		mod.rendered = append(mod.rendered, polymorphic.Code)
		mod.models = append(mod.models, tbgEncounterDBPolyName)
		mod.exported = append(mod.exported, tbgEncounterDBPolyName)
		for _, importLine := range polymorphic.Imports {
			mod.imports[importLine] = true
		}
	}
	return mod, nil
}

func (e *modelEmitter) renderOne(declaration *schema.Declaration, mod *renderedModule) error {
	special, err := emitSpecialClass(declaration)
	if err != nil {
		return err
	}
	switch {
	case special.Handled:
		mod.rendered = append(mod.rendered, special.Code)
		for _, importLine := range special.Imports {
			mod.imports[importLine] = true
		}
		mod.models = append(mod.models, declaration.Name)
	case declaration.IsEnum:
		sourceDeclaration, enumErr := emitEnum(declaration)
		if enumErr != nil {
			return enumErr
		}
		mod.rendered = append(mod.rendered, sourceDeclaration)
	default:
		sourceDeclaration, classImports, modelErr := e.emitModel(declaration)
		if modelErr != nil {
			return modelErr
		}
		for _, importLine := range classImports {
			if importLine != "from typing import Any" {
				mod.imports[importLine] = true
			}
		}
		mod.rendered = append(mod.rendered, sourceDeclaration)
		mod.models = append(mod.models, declaration.Name)
	}
	mod.exported = append(mod.exported, declaration.Name)
	return nil
}

func assembleModelsSource(mod *renderedModule) string {
	dynamicImports := make([]string, 0, len(mod.imports))
	for importLine := range mod.imports {
		dynamicImports = append(dynamicImports, importLine)
	}
	slices.Sort(dynamicImports)

	var source strings.Builder
	source.WriteString("from __future__ import annotations\n\n")
	for _, importLine := range dynamicImports {
		source.WriteString(importLine)
		source.WriteByte('\n')
	}
	source.WriteString(strings.TrimSuffix(archiveModelPreambleRaw, "\n"))
	for _, declaration := range mod.rendered {
		source.WriteString("\n\n")
		source.WriteString(declaration)
	}
	if len(mod.models) > 0 {
		source.WriteByte('\n')
		for _, name := range mod.models {
			source.WriteByte('\n')
			source.WriteString(name)
			source.WriteString(".model_rebuild()")
		}
	}
	source.WriteByte('\n')
	return source.String()
}

func isReservedModuleBinding(name string) bool {
	switch name {
	case "IntEnum", "StrEnum", "Any",
		"BaseModel", "ConfigDict", "Field", "RootModel",
		"field_serializer", "field_validator", "model_serializer", "model_validator",
		pyTypeDatetime, pyTypeTimedelta,
		"_json",
		"_ArchiveModel", pyTypeVector2, pyTypeVector3, pyTypeVector4, pyTypeQuaternion, pyTypeColor,
		tbgEncounterDBPolyName:
		return true
	default:
		return false
	}
}

func emitEnum(declaration *schema.Declaration) (string, error) {
	base := "IntEnum"
	stringValues := declaration.Converter == schema.ConverterStringEnum
	if stringValues {
		base = "StrEnum"
	}

	var source strings.Builder
	fmt.Fprintf(&source, "class %s(%s):\n", declaration.Name, base)
	if len(declaration.EnumValues) == 0 {
		source.WriteString("    pass")
		return source.String(), nil
	}

	seen := make(map[string]string, len(declaration.EnumValues))
	nextValue := int64(0)
	for _, value := range declaration.EnumValues {
		member := pythonEnumMember(value.Name)
		if previous, exists := seen[member]; exists {
			return "", fmt.Errorf("enum %s members %q and %q both map to Python name %q", declaration.Name, previous, value.Name, member)
		}
		seen[member] = value.Name

		if stringValues {
			fmt.Fprintf(&source, "    %s = %s\n", member, strconv.Quote(value.Name))
			continue
		}

		emitted := nextValue
		if strings.TrimSpace(value.Value) != "" {
			parsed, err := strconv.ParseInt(strings.TrimSpace(value.Value), 0, 64)
			if err != nil {
				return "", fmt.Errorf("emit enum %s member %s value %q: expected numeric literal: %w", declaration.Name, value.Name, value.Value, err)
			}
			emitted = parsed
		}
		fmt.Fprintf(&source, "    %s = %d\n", member, emitted)
		nextValue = emitted + 1
	}
	return strings.TrimSuffix(source.String(), "\n"), nil
}

func (e *modelEmitter) emitModel(declaration *schema.Declaration) (string, []string, error) {
	seen := make(map[string]string, len(declaration.Members))
	for _, member := range declaration.Members {
		name := pythonIdentifier(member.Name)
		if previous, exists := seen[name]; exists {
			return "", nil, fmt.Errorf("model %s members %q and %q both map to Python name %q", declaration.Name, previous, member.Name, name)
		}
		seen[name] = member.Name
	}

	bases := e.modelBases(declaration)
	if len(bases) == 0 {
		bases = []string{"_ArchiveModel"}
	}
	var source strings.Builder
	fmt.Fprintf(&source, "class %s(%s):\n", declaration.Name, strings.Join(bases, ", "))
	if len(declaration.Members) == 0 {
		source.WriteString("    pass")
		return source.String(), nil, nil
	}

	var imports []string
	mappedTypes := make([]string, len(declaration.Members))
	for i, member := range declaration.Members {
		field, err := e.fieldExpression(declaration, member)
		if err != nil {
			return "", nil, err
		}
		mappedTypes[i] = field.mappedType
		source.WriteString("    ")
		source.WriteString(field.expression)
		source.WriteByte('\n')
		imports = append(imports, field.imports...)
	}
	for i, member := range declaration.Members {
		methods, methodImports, err := emitSpecialFieldMethods(declaration.QualifiedName(), member, mappedTypes[i])
		if err != nil {
			return "", nil, err
		}
		imports = append(imports, methodImports...)
		if methods == "" {
			continue
		}
		source.WriteByte('\n')
		source.WriteString(methods)
		source.WriteByte('\n')
	}
	return strings.TrimSuffix(source.String(), "\n"), imports, nil
}

func (e *modelEmitter) modelBases(declaration *schema.Declaration) []string {
	bases := make([]string, 0, len(declaration.BaseTypes))
	for _, baseExpression := range declaration.BaseTypes {
		if baseExpression.Kind != csharp.TypeNamed || len(baseExpression.Arguments) != 0 {
			continue
		}
		base, err := e.schema.Resolve(baseExpression.Name, declaration.Scope(), nil)
		if err != nil || !e.selected[base.QualifiedName()] {
			continue
		}
		if base.IsEnum || base.IsCollectionSubclass || (base.IsInterface && !base.HasSerializableMembers) {
			continue
		}
		bases = append(bases, base.Name)
	}
	return bases
}

func (e *modelEmitter) fieldExpression(declaration *schema.Declaration, member schema.Member) (renderedField, error) {
	annotation, err := e.resolveFieldAnnotation(declaration, member)
	if err != nil {
		return renderedField{}, err
	}

	arguments := make([]string, 0, 3)
	if member.Default != nil {
		defaultValue, defErr := e.mapFieldDefault(member)
		if defErr != nil {
			return renderedField{}, fmt.Errorf("map default for field %s.%s: %w", declaration.QualifiedName(), member.Name, defErr)
		}
		arguments = append(arguments, "default="+defaultValue)
	}
	arguments = append(arguments, "alias="+strconv.Quote(member.WireName))

	metadata := make([]string, 0, 2)
	if member.OmitNull {
		metadata = append(metadata, `"ba_omit_none": True`)
	}
	if member.OmitDefault {
		metadata = append(metadata, `"ba_omit_default": True`)
	}
	if len(metadata) > 0 {
		arguments = append(arguments, "json_schema_extra={"+strings.Join(metadata, ", ")+"}")
	}

	expr := pythonIdentifier(member.Name) + ": " + annotation.Expr + " = Field(" + strings.Join(arguments, ", ") + ")"
	return renderedField{
		expression: expr,
		mappedType: annotation.Expr,
		imports:    annotation.Imports,
	}, nil
}

func (e *modelEmitter) resolveFieldAnnotation(declaration *schema.Declaration, member schema.Member) (TypeRef, error) {
	if member.Converter == schema.ConverterTBGEncounterDB {
		if !e.tbgWrapperAvailable {
			return TypeRef{}, fmt.Errorf(
				"TBGEncounterDBConverter on %s.%s requires %s, but the wrapper is unavailable",
				declaration.QualifiedName(), member.Name, tbgEncounterDBPolyName,
			)
		}
		return TypeRef{Expr: tbgEncounterDBPolyName}, nil
	}
	if member.Converter == schema.ConverterStringEnum {
		return TypeRef{Expr: pyTypeStr}, nil
	}
	annotation, err := e.mapper.MapTypeExpr(member.Type, declaration.Scope())
	if err != nil {
		return TypeRef{}, fmt.Errorf("map field %s.%s type %q: %w", declaration.QualifiedName(), member.Name, member.SourceType, err)
	}
	return annotation, nil
}

func (e *modelEmitter) mapFieldDefault(member schema.Member) (string, error) {
	if member.Converter == schema.ConverterStringEnum && member.Default.Kind == csharp.LiteralEnum {
		return strconv.Quote(member.Default.EnumMember), nil
	}
	return e.mapper.MapLiteral(*member.Default)
}

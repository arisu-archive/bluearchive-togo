// Package python generates deterministic Pydantic models from normalized schemas.
package python

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
)

// Generator renders a normalized schema as a Python module.
type Generator struct{}

// New returns a Python generator.
func New() *Generator { return &Generator{} }

// Name returns the target identifier used by converter orchestration.
func (g *Generator) Name() string { return "python" }

// Generate returns deterministic models.py and __init__.py artifacts.
func (g *Generator) Generate(schema *types.Schema) ([]generator.Artifact, error) {
	if schema == nil {
		return nil, fmt.Errorf("generate Python models: schema is nil")
	}
	mapper := NewMapper(schema)
	models, exported, err := generateModels(schema.Declarations, schema, mapper)
	if err != nil {
		return nil, err
	}
	initSource := generateInit(exported)
	return []generator.Artifact{
		{Path: "models.py", Content: []byte(models)},
		{Path: "__init__.py", Content: []byte(initSource)},
	}, nil
}

func generateInit(exported []string) string {
	ordered := append([]string(nil), exported...)
	sort.Strings(ordered)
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
	declarations []*types.Declaration,
	schema *types.Schema,
	mapper *Mapper,
) (string, []string, error) {
	selected := make(map[string]bool, len(declarations))
	exportedByName := make(map[string]string, len(declarations))
	for i, declaration := range declarations {
		if declaration == nil {
			return "", nil, fmt.Errorf("generate Python models: declaration at index %d is nil", i)
		}
		qualified := declaration.QualifiedName()
		selected[qualified] = true
		if !isPythonDeclarationIdentifier(declaration.Name) {
			return "", nil, fmt.Errorf("generated class %s has invalid Python declaration identifier %q", qualified, declaration.Name)
		}
		if isReservedModuleBinding(declaration.Name) {
			return "", nil, fmt.Errorf("generated class %s conflicts with reserved Python module binding %q", qualified, declaration.Name)
		}
		if previous, exists := exportedByName[declaration.Name]; exists {
			return "", nil, fmt.Errorf("duplicate exported class name %q: %s and %s", declaration.Name, previous, qualified)
		}
		exportedByName[declaration.Name] = qualified
	}
	polymorphic, err := selectedTBGEncounterPoly(declarations)
	if err != nil {
		return "", nil, err
	}

	rendered := make([]string, 0, len(declarations)+1)
	models := make([]string, 0, len(declarations)+1)
	imports := make(map[string]bool)
	exported := make([]string, 0, len(declarations)+1)
	for _, declaration := range declarations {
		var sourceDeclaration string
		special, err := emitSpecialClass(declaration)
		if err != nil {
			return "", nil, err
		}
		if special.Handled {
			sourceDeclaration = special.Code
			for _, importLine := range special.Imports {
				imports[importLine] = true
			}
			models = append(models, declaration.Name)
		} else if declaration.IsEnum {
			var err error
			sourceDeclaration, err = emitEnum(declaration)
			if err != nil {
				return "", nil, err
			}
		} else {
			var classImports []string
			var err error
			sourceDeclaration, classImports, err = emitModel(declaration, selected, schema, mapper, polymorphic.Handled)
			if err != nil {
				return "", nil, err
			}
			for _, importLine := range classImports {
				if importLine != "from typing import Any" {
					imports[importLine] = true
				}
			}
			models = append(models, declaration.Name)
		}
		rendered = append(rendered, sourceDeclaration)
		exported = append(exported, declaration.Name)
	}
	if polymorphic.Handled {
		rendered = append(rendered, polymorphic.Code)
		models = append(models, tbgEncounterDBPolyName)
		exported = append(exported, tbgEncounterDBPolyName)
		for _, importLine := range polymorphic.Imports {
			imports[importLine] = true
		}
	}

	dynamicImports := make([]string, 0, len(imports))
	for importLine := range imports {
		dynamicImports = append(dynamicImports, importLine)
	}
	sort.Strings(dynamicImports)

	var source strings.Builder
	source.WriteString("from __future__ import annotations\n\n")
	for _, importLine := range dynamicImports {
		source.WriteString(importLine)
		source.WriteByte('\n')
	}
	source.WriteString(archiveModelPreamble)
	for _, declaration := range rendered {
		source.WriteString("\n\n")
		source.WriteString(declaration)
	}
	if len(models) > 0 {
		source.WriteByte('\n')
		for _, name := range models {
			source.WriteByte('\n')
			source.WriteString(name)
			source.WriteString(".model_rebuild()")
		}
	}
	source.WriteByte('\n')
	return source.String(), exported, nil
}

func isReservedModuleBinding(name string) bool {
	switch name {
	case "IntEnum", "StrEnum", "Any",
		"BaseModel", "ConfigDict", "Field", "RootModel",
		"field_serializer", "field_validator", "model_serializer", "model_validator",
		"datetime", "timedelta",
		"_json",
		"_ArchiveModel", "Vector2", "Vector3", "Vector4", "Quaternion", "Color",
		tbgEncounterDBPolyName:
		return true
	default:
		return false
	}
}

const archiveModelPreamble = `from enum import IntEnum, StrEnum
from typing import Any

from pydantic import BaseModel, ConfigDict, Field, RootModel, field_serializer, field_validator, model_serializer, model_validator


class _ArchiveModel(BaseModel):
    model_config = ConfigDict(populate_by_name=True)

    @model_serializer(mode="wrap")
    def _archive_serialize(self, handler):
        data = handler(self)
        for name, field in type(self).model_fields.items():
            extra = field.json_schema_extra or {}
            value = getattr(self, name)
            omit_none = extra.get("ba_omit_none", False) and value is None
            omit_default = (
                extra.get("ba_omit_default", False)
                and not field.is_required()
                and value == field.default
            )
            if omit_none or omit_default:
                data.pop(name, None)
                if field.alias:
                    data.pop(field.alias, None)
        return data


class Vector2(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")


class Vector3(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")
    z: float = Field(alias="Z")


class Vector4(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")
    z: float = Field(alias="Z")
    w: float = Field(alias="W")


class Quaternion(Vector4):
    pass


class Color(_ArchiveModel):
    r: float = Field(alias="R")
    g: float = Field(alias="G")
    b: float = Field(alias="B")
    a: float = Field(alias="A")`

func emitEnum(declaration *types.Declaration) (string, error) {
	base := "IntEnum"
	stringValues := declaration.Converter == types.ConverterStringEnum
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

func emitModel(
	declaration *types.Declaration,
	selected map[string]bool,
	schema *types.Schema,
	mapper *Mapper,
	tbgWrapperAvailable bool,
) (string, []string, error) {
	seen := make(map[string]string, len(declaration.Members))
	for _, member := range declaration.Members {
		name := pythonIdentifier(member.Name)
		if previous, exists := seen[name]; exists {
			return "", nil, fmt.Errorf("model %s members %q and %q both map to Python name %q", declaration.Name, previous, member.Name, name)
		}
		seen[name] = member.Name
	}

	bases := modelBases(declaration, selected, schema)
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
		expression, mappedType, fieldImports, err := fieldExpression(member, mapper, declaration, tbgWrapperAvailable)
		if err != nil {
			return "", nil, err
		}
		mappedTypes[i] = mappedType
		source.WriteString("    ")
		source.WriteString(expression)
		source.WriteByte('\n')
		imports = append(imports, fieldImports...)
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

func modelBases(declaration *types.Declaration, selected map[string]bool, schema *types.Schema) []string {
	bases := make([]string, 0, len(declaration.BaseTypes))
	for _, baseExpression := range declaration.BaseTypes {
		if baseExpression.Kind != types.TypeNamed || len(baseExpression.Arguments) != 0 {
			continue
		}
		base, err := schema.LookupByNameWithMappings(baseExpression.Name, declaration.Namespace, nil)
		if err != nil || !selected[base.QualifiedName()] {
			continue
		}
		if base.IsEnum || base.IsCollectionSubclass || base.IsInterface && !base.HasSerializableMembers {
			continue
		}
		bases = append(bases, base.Name)
	}
	return bases
}

func fieldExpression(
	member types.Member,
	mapper *Mapper,
	declaration *types.Declaration,
	tbgWrapperAvailable bool,
) (string, string, []string, error) {
	annotation := TypeRef{Expr: "str"}
	var err error
	if member.Converter == types.ConverterTBGEncounterDB {
		if !tbgWrapperAvailable {
			return "", "", nil, fmt.Errorf(
				"TBGEncounterDBConverter on %s.%s requires %s, but the wrapper is unavailable",
				declaration.QualifiedName(), member.Name, tbgEncounterDBPolyName,
			)
		}
		annotation.Expr = tbgEncounterDBPolyName
	} else if member.Converter != types.ConverterStringEnum {
		annotation, err = mapper.MapTypeExpr(member.Type, declaration.Namespace, declaration.Name)
		if err != nil {
			return "", "", nil, fmt.Errorf("map field %s.%s type %q: %w", declaration.QualifiedName(), member.Name, member.SourceType, err)
		}
	}

	wireName := member.WireName
	arguments := make([]string, 0, 3)
	if member.Default != nil {
		var defaultValue string
		if member.Converter == types.ConverterStringEnum {
			defaultValue, err = mapStringEnumDefault(*member.Default, mapper)
		} else {
			defaultValue, err = mapper.MapLiteral(*member.Default)
		}
		if err != nil {
			return "", "", nil, fmt.Errorf("map default for field %s.%s: %w", declaration.QualifiedName(), member.Name, err)
		}
		arguments = append(arguments, "default="+defaultValue)
	}
	arguments = append(arguments, "alias="+strconv.Quote(wireName))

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

	return pythonIdentifier(member.Name) + ": " + annotation.Expr + " = Field(" + strings.Join(arguments, ", ") + ")", annotation.Expr, annotation.Imports, nil
}

func mapStringEnumDefault(literal types.Literal, mapper *Mapper) (string, error) {
	if literal.Kind == types.LiteralEnum {
		return strconv.Quote(literal.EnumMember), nil
	}
	return mapper.MapLiteral(literal)
}

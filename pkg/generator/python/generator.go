// Package python generates deterministic Pydantic models from parsed C# metadata.
package python

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// Generator renders parsed C# metadata as a Python module.
type Generator struct{}

var _ backend.Backend = (*Generator)(nil)

// New returns a Python generator.
func New() *Generator { return &Generator{} }

// Name returns the backend identifier used by converter orchestration.
func (g *Generator) Name() string { return "python" }

// Generate returns deterministic models.py and __init__.py artifacts.
func (g *Generator) Generate(classes []*types.ClassInfo, registry *types.Registry) ([]backend.Artifact, error) {
	if registry == nil {
		return nil, fmt.Errorf("generate Python models: registry is nil")
	}
	ordered, err := orderForEmission(classes, registry)
	if err != nil {
		return nil, err
	}
	mapper := NewMapper(registry)
	models, exported, err := generateModels(ordered, registry, mapper)
	if err != nil {
		return nil, err
	}
	initSource := generateInit(exported)
	return []backend.Artifact{
		{Path: "models.py", Content: []byte(models)},
		{Path: "__init__.py", Content: []byte(initSource)},
	}, nil
}

func orderForEmission(classes []*types.ClassInfo, registry *types.Registry) ([]*types.ClassInfo, error) {
	candidates := append([]*types.ClassInfo(nil), classes...)
	for i, class := range candidates {
		if class == nil {
			return nil, fmt.Errorf("order Python models: class at index %d is nil", i)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return qualifiedName(candidates[i]) < qualifiedName(candidates[j])
	})

	selected := make(map[string]*types.ClassInfo, len(candidates))
	for _, class := range candidates {
		name := qualifiedName(class)
		if _, exists := selected[name]; exists {
			return nil, fmt.Errorf("duplicate selected class %s", name)
		}
		selected[name] = class
	}

	state := make(map[string]uint8, len(candidates))
	stack := make([]string, 0, len(candidates))
	ordered := make([]*types.ClassInfo, 0, len(candidates))
	var visit func(*types.ClassInfo) error
	visit = func(class *types.ClassInfo) error {
		name := qualifiedName(class)
		switch state[name] {
		case 2:
			return nil
		case 1:
			cycleStart := 0
			for i, stacked := range stack {
				if stacked == name {
					cycleStart = i
					break
				}
			}
			cycle := append(append([]string(nil), stack[cycleStart:]...), name)
			return fmt.Errorf("inheritance cycle: %s", strings.Join(cycle, " -> "))
		}

		state[name] = 1
		stack = append(stack, name)
		dependencies := make([]*types.ClassInfo, 0, len(class.BaseTypes))
		seenDependencies := make(map[string]bool)
		for _, baseName := range class.BaseTypes {
			base, ok := selectedBase(baseName, class.Namespace, selected, registry)
			if ok && !seenDependencies[qualifiedName(base)] {
				dependencies = append(dependencies, base)
				seenDependencies[qualifiedName(base)] = true
			}
		}
		for _, field := range serializableFields(class) {
			dependency, ok := selectedDefaultDependency(field, class.Namespace, selected, registry)
			if ok && !seenDependencies[qualifiedName(dependency)] {
				dependencies = append(dependencies, dependency)
				seenDependencies[qualifiedName(dependency)] = true
			}
		}
		sort.SliceStable(dependencies, func(i, j int) bool {
			return qualifiedName(dependencies[i]) < qualifiedName(dependencies[j])
		})
		for _, dependency := range dependencies {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = 2
		ordered = append(ordered, class)
		return nil
	}

	for _, class := range candidates {
		if err := visit(class); err != nil {
			return nil, err
		}
	}
	return ordered, nil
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

func generateModels(classes []*types.ClassInfo, registry *types.Registry, mapper *Mapper) (string, []string, error) {
	selected := make(map[string]bool, len(classes))
	exportedByName := make(map[string]string, len(classes))
	for _, class := range classes {
		qualified := qualifiedName(class)
		selected[qualified] = true
		if !isPythonDeclarationIdentifier(class.Name) {
			return "", nil, fmt.Errorf("generated class %s has invalid Python declaration identifier %q", qualified, class.Name)
		}
		if isReservedModuleBinding(class.Name) {
			return "", nil, fmt.Errorf("generated class %s conflicts with reserved Python module binding %q", qualified, class.Name)
		}
		if previous, exists := exportedByName[class.Name]; exists {
			return "", nil, fmt.Errorf("duplicate exported class name %q: %s and %s", class.Name, previous, qualified)
		}
		exportedByName[class.Name] = qualified
	}
	polymorphic, err := selectedTBGEncounterPoly(classes, selected, registry)
	if err != nil {
		return "", nil, err
	}

	declarations := make([]string, 0, len(classes)+1)
	models := make([]string, 0, len(classes)+1)
	imports := make(map[string]bool)
	exported := make([]string, 0, len(classes)+1)
	for _, class := range classes {
		var declaration string
		special, err := emitSpecialClass(class, selected, registry)
		if err != nil {
			return "", nil, err
		}
		if special.Handled {
			declaration = special.Code
			for _, importLine := range special.Imports {
				imports[importLine] = true
			}
			models = append(models, class.Name)
		} else if class.IsEnum {
			var err error
			declaration, err = emitEnum(class)
			if err != nil {
				return "", nil, err
			}
		} else {
			var classImports []string
			var err error
			declaration, classImports, err = emitModel(class, selected, registry, mapper, polymorphic.Handled)
			if err != nil {
				return "", nil, err
			}
			for _, importLine := range classImports {
				if importLine != "from typing import Any" {
					imports[importLine] = true
				}
			}
			models = append(models, class.Name)
		}
		declarations = append(declarations, declaration)
		exported = append(exported, class.Name)
	}
	if polymorphic.Handled {
		declarations = append(declarations, polymorphic.Code)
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
	for _, declaration := range declarations {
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

func emitEnum(class *types.ClassInfo) (string, error) {
	base := "IntEnum"
	stringValues := class.JsonConverter == "StringEnumConverter"
	if stringValues {
		base = "StrEnum"
	}

	var source strings.Builder
	fmt.Fprintf(&source, "class %s(%s):\n", class.Name, base)
	if len(class.EnumValues) == 0 {
		source.WriteString("    pass")
		return source.String(), nil
	}

	seen := make(map[string]string, len(class.EnumValues))
	nextValue := int64(0)
	for _, value := range class.EnumValues {
		member := pythonEnumMember(value.Name)
		if previous, exists := seen[member]; exists {
			return "", fmt.Errorf("enum %s members %q and %q both map to Python name %q", class.Name, previous, value.Name, member)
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
				return "", fmt.Errorf("emit enum %s member %s value %q: expected numeric literal: %w", class.Name, value.Name, value.Value, err)
			}
			emitted = parsed
		}
		fmt.Fprintf(&source, "    %s = %d\n", member, emitted)
		nextValue = emitted + 1
	}
	return strings.TrimSuffix(source.String(), "\n"), nil
}

func emitModel(class *types.ClassInfo, selected map[string]bool, registry *types.Registry, mapper *Mapper, tbgWrapperAvailable bool) (string, []string, error) {
	fields := serializableFields(class)
	if class.JsonConverter == tbgEncounterDBConverter {
		for i := range fields {
			if fields[i].Name == tbgRewardFieldName {
				fields[i].JsonConverter = "JsonStringConverter"
			}
		}
	}
	seen := make(map[string]string, len(fields))
	for _, field := range fields {
		name := pythonIdentifier(field.Name)
		if previous, exists := seen[name]; exists {
			return "", nil, fmt.Errorf("model %s members %q and %q both map to Python name %q", class.Name, previous, field.Name, name)
		}
		seen[name] = field.Name
	}

	bases := modelBases(class, selected, registry)
	if len(bases) == 0 {
		bases = []string{"_ArchiveModel"}
	}
	var source strings.Builder
	fmt.Fprintf(&source, "class %s(%s):\n", class.Name, strings.Join(bases, ", "))
	if len(fields) == 0 {
		source.WriteString("    pass")
		return source.String(), nil, nil
	}

	var imports []string
	mappedTypes := make([]string, len(fields))
	for i, field := range fields {
		expression, mappedType, fieldImports, err := fieldExpression(field, mapper, class, tbgWrapperAvailable)
		if err != nil {
			return "", nil, err
		}
		mappedTypes[i] = mappedType
		source.WriteString("    ")
		source.WriteString(expression)
		source.WriteByte('\n')
		imports = append(imports, fieldImports...)
	}
	for i, field := range fields {
		methods, methodImports, err := emitSpecialFieldMethods(qualifiedName(class), field, mappedTypes[i])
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

func modelBases(class *types.ClassInfo, selected map[string]bool, registry *types.Registry) []string {
	bases := make([]string, 0, len(class.BaseTypes))
	for _, baseName := range class.BaseTypes {
		if strings.Contains(baseName, "<") {
			continue
		}
		base, ok := lookupBase(baseName, class.Namespace, registry)
		if !ok || !selected[qualifiedName(base)] {
			continue
		}
		if base.IsEnum || base.IsCollectionSubclass() || base.IsInterface && !base.HasSerializableMembers() {
			continue
		}
		bases = append(bases, base.Name)
	}
	return bases
}

func serializableFields(class *types.ClassInfo) []pythonField {
	fields := make([]pythonField, 0, len(class.Fields)+len(class.Properties))
	for _, field := range class.Fields {
		if !isSerializable(field.Modifiers, field.Tags) {
			continue
		}
		fields = append(fields, pythonField{
			Name: field.Name, CSType: field.Type, DefaultValue: field.DefaultValue,
			JsonConverter: field.JsonConverter, JsonName: field.JsonName,
			JsonNullHandling: field.JsonNullHandling, JsonDefaultHandling: field.JsonDefaultHandling,
		})
	}
	for _, property := range class.Properties {
		if !property.HasGetter || !isSerializable(property.Modifiers, property.Tags) {
			continue
		}
		fields = append(fields, pythonField{
			Name: property.Name, CSType: property.Type, DefaultValue: property.DefaultValue,
			JsonConverter: property.JsonConverter, JsonName: property.JsonName,
			JsonNullHandling: property.JsonNullHandling, JsonDefaultHandling: property.JsonDefaultHandling,
		})
	}
	return fields
}

type pythonField struct {
	Name                string
	CSType              string
	DefaultValue        *string
	JsonConverter       string
	JsonName            *string
	JsonNullHandling    string
	JsonDefaultHandling string
}

func fieldExpression(field pythonField, mapper *Mapper, class *types.ClassInfo, tbgWrapperAvailable bool) (string, string, []string, error) {
	annotation := TypeRef{Expr: "str"}
	var err error
	if field.JsonConverter == tbgEncounterDBConverter {
		if !tbgWrapperAvailable {
			return "", "", nil, fmt.Errorf(
				"JsonConverter %q on %s.%s requires %s, but the wrapper is unavailable",
				field.JsonConverter, qualifiedName(class), field.Name, tbgEncounterDBPolyName,
			)
		}
		annotation.Expr = tbgEncounterDBPolyName
	} else if field.JsonConverter != "StringEnumConverter" {
		annotation, err = mapper.MapType(field.CSType, class.Namespace, class.Name)
		if err != nil {
			return "", "", nil, fmt.Errorf("map field %s.%s type %q: %w", qualifiedName(class), field.Name, field.CSType, err)
		}
	}

	wireName := field.Name
	if field.JsonName != nil {
		wireName = *field.JsonName
	}
	arguments := make([]string, 0, 3)
	if field.DefaultValue != nil {
		var defaultValue string
		if field.JsonConverter == "StringEnumConverter" {
			defaultValue, err = mapStringEnumDefault(*field.DefaultValue, mapper)
		} else {
			defaultValue, err = mapper.MapDefault(*field.DefaultValue)
		}
		if err != nil {
			return "", "", nil, fmt.Errorf("map default for field %s.%s: %w", qualifiedName(class), field.Name, err)
		}
		arguments = append(arguments, "default="+defaultValue)
	}
	arguments = append(arguments, "alias="+strconv.Quote(wireName))

	metadata := make([]string, 0, 2)
	if field.JsonNullHandling == "Ignore" {
		metadata = append(metadata, `"ba_omit_none": True`)
	}
	if field.JsonDefaultHandling == "Ignore" || field.JsonDefaultHandling == "IgnoreAndPopulate" {
		metadata = append(metadata, `"ba_omit_default": True`)
	}
	if len(metadata) > 0 {
		arguments = append(arguments, "json_schema_extra={"+strings.Join(metadata, ", ")+"}")
	}

	return pythonIdentifier(field.Name) + ": " + annotation.Expr + " = Field(" + strings.Join(arguments, ", ") + ")", annotation.Expr, annotation.Imports, nil
}

func mapStringEnumDefault(raw string, mapper *Mapper) (string, error) {
	value := strings.TrimSpace(raw)
	if separator := strings.LastIndex(value, "."); separator > 0 && separator < len(value)-1 {
		return strconv.Quote(value[separator+1:]), nil
	}
	return mapper.MapDefault(raw)
}

func isSerializable(modifiers, tags []string) bool {
	for _, modifier := range modifiers {
		if strings.EqualFold(modifier, "public") {
			return true
		}
	}
	for _, tag := range tags {
		if strings.EqualFold(tag, "JsonProperty") {
			return true
		}
	}
	return false
}

func selectedBase(baseName, currentNamespace string, selected map[string]*types.ClassInfo, registry *types.Registry) (*types.ClassInfo, bool) {
	base, ok := lookupBase(baseName, currentNamespace, registry)
	if !ok {
		return nil, false
	}
	selectedClass, ok := selected[qualifiedName(base)]
	return selectedClass, ok
}

func selectedDefaultDependency(field pythonField, currentNamespace string, selected map[string]*types.ClassInfo, registry *types.Registry) (*types.ClassInfo, bool) {
	if field.DefaultValue == nil || field.JsonConverter == "StringEnumConverter" {
		return nil, false
	}
	parts := strings.Split(strings.TrimSpace(*field.DefaultValue), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, false
	}
	return selectedBase(parts[0], currentNamespace, selected, registry)
}

func lookupBase(baseName, currentNamespace string, registry *types.Registry) (*types.ClassInfo, bool) {
	baseName = strings.TrimSpace(baseName)
	if strings.Contains(baseName, "<") {
		return nil, false
	}
	if class, ok := registry.Lookup(baseName); ok {
		return class, true
	}
	class, err := registry.LookupByNameWithMappings(baseName, currentNamespace, nil)
	return class, err == nil
}

func qualifiedName(class *types.ClassInfo) string {
	if class.Namespace == "" {
		return "." + class.Name
	}
	return class.Namespace + "." + class.Name
}

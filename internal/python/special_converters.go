package python

import (
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

type specialResult struct {
	Handled bool
	Code    string
	Imports []string
}

const tbgEncounterDBPolyName = "TBGEncounterDBPoly"

func emitSpecialClass(declaration *schema.Declaration) (specialResult, error) {
	switch declaration.Converter {
	case schema.ConverterNone, schema.ConverterStringEnum, schema.ConverterTBGEncounterDB:
		return specialResult{}, nil
	case schema.ConverterKillLogCollection:
		return specialResult{Handled: true, Code: emitKillLogCollection(declaration.Name)}, nil
	default:
		return specialResult{}, fmt.Errorf("unsupported converter %d on class %s", declaration.Converter, declaration.QualifiedName())
	}
}

func emitSpecialFieldMethods(className string, member schema.Member, mappedType string) (string, []string, error) {
	switch member.Converter {
	case schema.ConverterNone, schema.ConverterStringEnum, schema.ConverterTBGEncounterDB:
		return "", nil, nil
	case schema.ConverterVector:
		return emitVectorField(className, member.Name, mappedType)
	case schema.ConverterTBGHexLocation:
		return emitHexField(className, member.Name, mappedType)
	case schema.ConverterJSONString:
		return emitJSONStringField(member.Name), []string{"import json as _json"}, nil
	default:
		return "", nil, fmt.Errorf("unsupported converter %d on %s.%s", member.Converter, className, member.Name)
	}
}

func emitVectorField(className, fieldName, mappedType string) (string, []string, error) {
	componentsByType := map[string][]string{
		pyTypeVector2: {"x", "y"},
		pyTypeVector3: {"x", "y", "z"},
		pyTypeVector4: {"x", "y", "z", "w"},
	}
	components, ok := componentsByType[mappedType]
	if !ok {
		return "", nil, fmt.Errorf(
			"unsupported JsonConverter %q on %s.%s: mapped type %q (expected Vector2/Vector3/Vector4)",
			"VectorConverter", className, fieldName, mappedType,
		)
	}

	name := pythonIdentifier(fieldName)
	aliases := make([]string, len(components))
	serialized := make([]string, len(components))
	for i, component := range components {
		aliases[i] = fmt.Sprintf("%q: value[%d]", strings.ToUpper(component), i)
		serialized[i] = "value." + component
	}

	var source strings.Builder
	fmt.Fprintf(&source, "    @field_validator(%q, mode=\"before\")\n", name)
	source.WriteString("    @classmethod\n")
	fmt.Fprintf(&source, "    def _validate_%s(cls, value):\n", name)
	fmt.Fprintf(&source, "        if isinstance(value, (list, tuple)) and len(value) == %d:\n", len(components))
	fmt.Fprintf(&source, "            return {%s}\n", strings.Join(aliases, ", "))
	source.WriteString("        return value\n\n")
	fmt.Fprintf(&source, "    @field_serializer(%q)\n", name)
	fmt.Fprintf(&source, "    def _serialize_%s(self, value: %s):\n", name, mappedType)
	fmt.Fprintf(&source, "        return [%s]", strings.Join(serialized, ", "))
	return source.String(), nil, nil
}

func emitHexField(className, fieldName, mappedType string) (string, []string, error) {
	if mappedType != "HexLocation" {
		return "", nil, fmt.Errorf(
			"unsupported JsonConverter %q on %s.%s: mapped type %q (expected HexLocation)",
			"TBGHexLocationConverter", className, fieldName, mappedType,
		)
	}

	name := pythonIdentifier(fieldName)
	var source strings.Builder
	fmt.Fprintf(&source, "    @field_validator(%q, mode=\"before\")\n", name)
	source.WriteString("    @classmethod\n")
	fmt.Fprintf(&source, "    def _validate_%s(cls, value):\n", name)
	source.WriteString("        if isinstance(value, str):\n")
	source.WriteString("            parts = [part.strip() for part in value.split(\",\")]\n")
	source.WriteString("            if len(parts) != 3:\n")
	source.WriteString("                raise ValueError(\"HexLocation expects three comma-separated components\")\n")
	source.WriteString("            return {\"X\": int(parts[0]), \"Y\": int(parts[1]), \"Z\": int(parts[2])}\n")
	source.WriteString("        return value\n\n")
	fmt.Fprintf(&source, "    @field_serializer(%q)\n", name)
	fmt.Fprintf(&source, "    def _serialize_%s(self, value: HexLocation):\n", name)
	source.WriteString("        return f\"{value.x},{value.y},{value.z}\"")
	return source.String(), nil, nil
}

func emitJSONStringField(fieldName string) string {
	name := pythonIdentifier(fieldName)
	var source strings.Builder
	fmt.Fprintf(&source, "    @field_validator(%q, mode=\"before\")\n", name)
	source.WriteString("    @classmethod\n")
	fmt.Fprintf(&source, "    def _validate_%s(cls, value):\n", name)
	source.WriteString("        return _json.loads(value) if isinstance(value, str) else value\n\n")
	fmt.Fprintf(&source, "    @field_serializer(%q)\n", name)
	fmt.Fprintf(&source, "    def _serialize_%s(self, value):\n", name)
	source.WriteString("        payload = value.model_dump(by_alias=True) if isinstance(value, BaseModel) else value\n")
	source.WriteString("        return _json.dumps(payload, separators=(\",\", \":\"))")
	return source.String()
}

func emitKillLogCollection(name string) string {
	var source strings.Builder
	fmt.Fprintf(&source, "class %s(RootModel[list[KillLog]]):\n", name)
	source.WriteString("    @model_validator(mode=\"before\")\n")
	source.WriteString("    @classmethod\n")
	source.WriteString("    def _from_wire(cls, value):\n")
	source.WriteString("        if isinstance(value, dict):\n")
	source.WriteString("            return [{\"Frame\": frame, \"EntityId\": {\"UniqueId\": int(key)}} for key, frame in value.items()]\n")
	source.WriteString("        return value\n\n")
	source.WriteString("    @model_serializer\n")
	source.WriteString("    def _to_wire(self):\n")
	source.WriteString("        return {\n")
	source.WriteString("            str(item.entity_id.unique_id): item.frame\n")
	source.WriteString("            for item in self.root\n")
	source.WriteString("            if item.entity_id is not None\n")
	source.WriteString("        }")
	return source.String()
}

func selectedTBGEncounterPoly(declarations []*schema.Declaration) (specialResult, error) {
	var base *schema.Declaration
	var spec *schema.PolymorphicSpec
	for _, declaration := range declarations {
		if declaration.Converter != schema.ConverterTBGEncounterDB ||
			declaration.Polymorphic == nil || len(declaration.Polymorphic.Cases) == 0 {
			continue
		}
		if base != nil {
			return specialResult{}, fmt.Errorf(
				"multiple selected classes require %s: %s and %s",
				tbgEncounterDBPolyName, base.QualifiedName(), declaration.QualifiedName(),
			)
		}
		base = declaration
		spec = declaration.Polymorphic
	}
	if base == nil {
		return specialResult{}, nil
	}
	return specialResult{Handled: true, Code: emitTBGEncounterPoly(spec.Cases)}, nil
}

func emitTBGEncounterPoly(cases []schema.PolymorphicCase) string {
	names := make([]string, len(cases))
	for i, polymorphicCase := range cases {
		names[i] = polymorphicCase.ClassName
	}
	slices.Sort(names)

	var source strings.Builder
	fmt.Fprintf(&source, "class %s(RootModel[%s]):\n", tbgEncounterDBPolyName, strings.Join(names, " | "))
	source.WriteString("    @model_validator(mode=\"before\")\n")
	source.WriteString("    @classmethod\n")
	source.WriteString("    def _dispatch(cls, value):\n")
	source.WriteString("        if isinstance(value, BaseModel):\n")
	source.WriteString("            return value\n")
	source.WriteString("        if not isinstance(value, dict):\n")
	fmt.Fprintf(&source, "            raise ValueError(%q)\n", tbgEncounterDBPolyName+" expects an object")
	source.WriteString("        model_type = {\n")
	for _, polymorphicCase := range cases {
		for _, discriminator := range polymorphicCase.Discriminators {
			fmt.Fprintf(&source, "            %d: %s,\n", discriminator, polymorphicCase.ClassName)
		}
	}
	source.WriteString("        }.get(value.get(\"type\"))\n")
	source.WriteString("        if model_type is None:\n")
	source.WriteString("            raise ValueError(f\"TBGEncounterDBPoly: unknown type {value.get('type')!r}\")\n")
	source.WriteString("        return model_type.model_validate(value)\n\n")
	source.WriteString("    @model_serializer\n")
	source.WriteString("    def _to_wire(self):\n")
	source.WriteString("        return self.root.model_dump(by_alias=True)")
	return source.String()
}

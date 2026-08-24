package python

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

const (
	tbgEncounterDBConverter = "TBGEncounterDBConverter"
	tbgEncounterDBPolyName  = "TBGEncounterDBPoly"
	tbgRewardFieldName      = "RewardUniqueIdByIndex"
)

type specialResult struct {
	Handled bool
	Code    string
	Imports []string
}

func emitSpecialClass(class *types.ClassInfo, _ map[string]bool, _ *types.Registry) (specialResult, error) {
	switch class.JsonConverter {
	case "", "StringEnumConverter":
		return specialResult{}, nil
	case "KillLogCollectionConverter":
		return specialResult{Handled: true, Code: emitKillLogCollection(class.Name)}, nil
	case tbgEncounterDBConverter:
		return specialResult{}, nil
	default:
		return specialResult{}, fmt.Errorf("unsupported JsonConverter %q on class %s", class.JsonConverter, qualifiedName(class))
	}
}

func emitSpecialFieldMethods(className string, field pythonField, mappedType string) (string, []string, error) {
	switch field.JsonConverter {
	case "", "StringEnumConverter", tbgEncounterDBConverter:
		return "", nil, nil
	case "VectorConverter":
		return emitVectorField(className, field.Name, mappedType)
	case "TBGHexLocationConverter":
		return emitHexField(className, field.Name, mappedType)
	case "JsonStringConverter":
		return emitJSONStringField(field.Name), []string{"import json as _json"}, nil
	default:
		return "", nil, fmt.Errorf("unsupported JsonConverter %q on %s.%s", field.JsonConverter, className, field.Name)
	}
}

func emitVectorField(className, fieldName, mappedType string) (string, []string, error) {
	componentsByType := map[string][]string{
		"Vector2": {"x", "y"},
		"Vector3": {"x", "y", "z"},
		"Vector4": {"x", "y", "z", "w"},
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
	return fmt.Sprintf(`class %s(RootModel[list[KillLog]]):
    @model_validator(mode="before")
    @classmethod
    def _from_wire(cls, value):
        if isinstance(value, dict):
            return [{"Frame": frame, "EntityId": {"UniqueId": int(key)}} for key, frame in value.items()]
        return value

    @model_serializer
    def _to_wire(self):
        return {
            str(item.entity_id.unique_id): item.frame
            for item in self.root
            if item.entity_id is not None
        }`, name)
}

func selectedTBGEncounterPoly(classes []*types.ClassInfo, selected map[string]bool, registry *types.Registry) (specialResult, error) {
	var base *types.ClassInfo
	var subclasses []*types.ClassInfo
	for _, class := range classes {
		if class.JsonConverter != tbgEncounterDBConverter {
			continue
		}
		direct := selectedDirectSubclasses(class, selected, registry)
		if len(direct) == 0 {
			continue
		}
		if base != nil {
			return specialResult{}, fmt.Errorf(
				"multiple selected classes require %s: %s and %s",
				tbgEncounterDBPolyName, qualifiedName(base), qualifiedName(class),
			)
		}
		base = class
		subclasses = direct
	}
	if base == nil {
		return specialResult{}, nil
	}
	return specialResult{Handled: true, Code: emitTBGEncounterPoly(subclasses)}, nil
}

func selectedDirectSubclasses(base *types.ClassInfo, selected map[string]bool, registry *types.Registry) []*types.ClassInfo {
	var subclasses []*types.ClassInfo
	for _, candidate := range registry.GetAllClasses() {
		if !selected[qualifiedName(candidate)] {
			continue
		}
		for _, baseName := range candidate.BaseTypes {
			if baseName == base.Name {
				subclasses = append(subclasses, candidate)
				break
			}
		}
	}
	sort.SliceStable(subclasses, func(i, j int) bool {
		return subclasses[i].Name < subclasses[j].Name
	})
	return subclasses
}

func emitTBGEncounterPoly(subclasses []*types.ClassInfo) string {
	names := make([]string, len(subclasses))
	available := make(map[string]bool, len(subclasses))
	for i, subclass := range subclasses {
		names[i] = subclass.Name
		available[subclass.Name] = true
	}

	discriminators := []struct {
		value int
		model string
	}{
		{value: 1, model: "TBGBattleEncounterDB"},
		{value: 2, model: "TBGBattleEncounterDB"},
		{value: 3, model: "TBGRandomEncounterDB"},
		{value: 4, model: "TBGFacilityEncounterDB"},
		{value: 5, model: "TBGTreasureBoxEncounterDB"},
	}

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
	for _, entry := range discriminators {
		if available[entry.model] {
			fmt.Fprintf(&source, "            %d: %s,\n", entry.value, entry.model)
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

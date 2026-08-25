package types

import (
	"fmt"
	"sort"
)

// ConverterKind identifies target-neutral Newtonsoft converter semantics.
type ConverterKind uint8

const (
	ConverterNone ConverterKind = iota
	ConverterStringEnum
	ConverterKillLogCollection
	ConverterVector
	ConverterTBGHexLocation
	ConverterJSONString
	ConverterTBGEncounterDB
)

// ParseConverter maps a C# converter type name to its shared semantic kind.
func ParseConverter(name string) (ConverterKind, error) {
	switch name {
	case "":
		return ConverterNone, nil
	case "StringEnumConverter":
		return ConverterStringEnum, nil
	case "KillLogCollectionConverter":
		return ConverterKillLogCollection, nil
	case "VectorConverter":
		return ConverterVector, nil
	case "TBGHexLocationConverter":
		return ConverterTBGHexLocation, nil
	case "JsonStringConverter":
		return ConverterJSONString, nil
	case "TBGEncounterDBConverter":
		return ConverterTBGEncounterDB, nil
	default:
		return ConverterNone, fmt.Errorf("unsupported JsonConverter %q", name)
	}
}

// ConverterDependencies returns classes required by converter semantics but
// not directly referenced by a member type.
func ConverterDependencies(class *ClassInfo, registry *Registry) []string {
	converter, err := ParseConverter(class.JsonConverter)
	if err != nil || converter != ConverterTBGEncounterDB {
		return nil
	}

	dependencies := make([]string, 0)
	for _, candidate := range registry.GetAllClasses() {
		if !directlyExtends(candidate, class.Name) {
			continue
		}
		dependencies = append(dependencies, qualifiedClassName(candidate))
	}
	sort.Strings(dependencies)
	return dependencies
}

func directlyExtends(class *ClassInfo, parentName string) bool {
	for _, base := range class.BaseTypes {
		expression, err := ParseTypeExpr(base)
		if err == nil && expression.Kind == TypeNamed && expression.Name == parentName {
			return true
		}
	}
	return false
}

func qualifiedClassName(class *ClassInfo) string {
	if class.Namespace == "" {
		return "." + class.Name
	}
	return class.Namespace + "." + class.Name
}

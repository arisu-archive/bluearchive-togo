package schema

import (
	"fmt"
	"slices"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

// ConverterKind identifies target-neutral Newtonsoft converter semantics.
type ConverterKind uint8

const (
	// ConverterNone indicates no special Newtonsoft JsonConverter semantics.
	ConverterNone ConverterKind = iota
	// ConverterStringEnum serializes enums as string names.
	ConverterStringEnum
	// ConverterKillLogCollection represents KillLogCollectionConverter semantics.
	ConverterKillLogCollection
	// ConverterVector represents Unity VectorConverter semantics.
	ConverterVector
	// ConverterTBGHexLocation represents TBGHexLocationConverter semantics.
	ConverterTBGHexLocation
	// ConverterJSONString represents JsonStringConverter (embedded JSON string) semantics.
	ConverterJSONString
	// ConverterTBGEncounterDB represents polymorphic TBGEncounterDBConverter semantics.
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
func ConverterDependencies(class *csharp.ClassInfo, registry *csharp.Registry) []string {
	converter, err := ParseConverter(class.JsonConverter)
	if err != nil || converter != ConverterTBGEncounterDB {
		return nil
	}

	dependencies := make([]string, 0)
	for _, candidate := range registry.GetAllClasses() {
		if !csharp.DirectlyExtends(candidate, class.Name) {
			continue
		}
		dependencies = append(dependencies, candidate.QualifiedName())
	}
	slices.Sort(dependencies)
	return dependencies
}

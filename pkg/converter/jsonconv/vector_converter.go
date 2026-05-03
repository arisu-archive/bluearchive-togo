package jsonconv

import (
	"fmt"
	"strings"
)

// vectorConverterFieldHandler emits a per-field wrapper that serializes
// Unity Vector{2,3,4} as a flat JSON array [x, y, ...] instead of the default
// {"X": ..., "Y": ...} object form. Mirrors Newtonsoft.Json.Converters.VectorConverter
// (BlueArchive Newtonsoft shim) which calls WriteVector(x, y, z?, w?).
type vectorConverterFieldHandler struct{}

func (vectorConverterFieldHandler) Name() string { return "VectorConverter" }

func (vectorConverterFieldHandler) Wrap(baseName, goType string) (string, Result, error) {
	var (
		dim        int
		components []string
	)
	switch goType {
	case "Vector2":
		dim = 2
		components = []string{"X", "Y"}
	case "Vector3":
		dim = 3
		components = []string{"X", "Y", "Z"}
	case "Vector4":
		dim = 4
		components = []string{"X", "Y", "Z", "W"}
	default:
		return "", Result{}, fmt.Errorf("VectorConverter: unsupported Go type %q (expected Vector2/Vector3/Vector4)", goType)
	}

	wrapper := baseName + "Vec"

	var b strings.Builder
	fmt.Fprintf(&b, "type %s %s\n\n", wrapper, goType)

	fmt.Fprintf(&b, "func (v %s) MarshalJSON() ([]byte, error) {\n", wrapper)
	fmt.Fprintf(&b, "\tout, err := json.Marshal([%d]float32{", dim)
	for i, c := range components {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "v.%s", c)
	}
	b.WriteString("})\n")
	b.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn nil, fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	b.WriteString("\t}\n")
	b.WriteString("\treturn out, nil\n")
	b.WriteString("}\n\n")

	fmt.Fprintf(&b, "func (v *%s) UnmarshalJSON(data []byte) error {\n", wrapper)
	fmt.Fprintf(&b, "\tvar a [%d]float32\n", dim)
	b.WriteString("\tif err := json.Unmarshal(data, &a); err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	b.WriteString("\t}\n")
	for i, c := range components {
		fmt.Fprintf(&b, "\tv.%s = a[%d]\n", c, i)
	}
	b.WriteString("\treturn nil\n}\n")

	return wrapper, Result{
		Code:    b.String(),
		Imports: []string{"encoding/json", "fmt"},
	}, nil
}

func init() {
	registerField(vectorConverterFieldHandler{})
}

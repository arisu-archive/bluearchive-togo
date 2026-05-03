package jsonconv

import (
	"fmt"
	"strings"
)

// jsonStringConverterFieldHandler emits a per-field wrapper that stringifies
// its inner value: the wire form is a JSON string whose contents are the
// inner JSON of the underlying Go type. Mirrors the Newtonsoft pattern of
// `JsonConvert.SerializeObject(...)` being called on a field and the result
// written as a JSON string value (double-encoded).
//
// This is a synthetic converter — there is no C# attribute named
// "JsonStringConverter". A class pre-processor injects this name onto specific
// fields of classes whose parent converter mandates the double-encoding.
type jsonStringConverterFieldHandler struct{}

func (jsonStringConverterFieldHandler) Name() string { return "JsonStringConverter" }

func (jsonStringConverterFieldHandler) Wrap(baseName, goType string) (string, Result, error) {
	wrapper := baseName + "Str"

	var b strings.Builder
	fmt.Fprintf(&b, "type %s %s\n\n", wrapper, goType)

	// Marshal: cast to a pointer of the underlying type so any pointer-receiver
	// MarshalJSON (e.g. mapx.OrderedMap) on goType is included in the method
	// set. Value cast misses pointer-receiver methods entirely.
	fmt.Fprintf(&b, "func (v %s) MarshalJSON() ([]byte, error) {\n", wrapper)
	fmt.Fprintf(&b, "\tinner, err := json.Marshal((*%s)(&v))\n", goType)
	b.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn nil, fmt.Errorf(\"%s marshal inner: %%w\", err)\n", wrapper)
	b.WriteString("\t}\n")
	b.WriteString("\tout, err := json.Marshal(string(inner))\n")
	b.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn nil, fmt.Errorf(\"%s marshal string: %%w\", err)\n", wrapper)
	b.WriteString("\t}\n")
	b.WriteString("\treturn out, nil\n")
	b.WriteString("}\n\n")

	fmt.Fprintf(&b, "func (v *%s) UnmarshalJSON(data []byte) error {\n", wrapper)
	b.WriteString("\tvar s string\n")
	b.WriteString("\tif err := json.Unmarshal(data, &s); err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"%s unmarshal string: %%w\", err)\n", wrapper)
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\tif err := json.Unmarshal([]byte(s), (*%s)(v)); err != nil {\n", goType)
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"%s unmarshal inner: %%w\", err)\n", wrapper)
	b.WriteString("\t}\n")
	b.WriteString("\treturn nil\n")
	b.WriteString("}\n")

	return wrapper, Result{
		Code:    b.String(),
		Imports: []string{"encoding/json", "fmt"},
	}, nil
}

func init() {
	registerField(jsonStringConverterFieldHandler{})
}

package jsonconv

import (
	"fmt"
	"strings"
)

// tbgHexLocationConverterFieldHandler emits a per-field wrapper that serializes
// MX.Campaign.HexLocation as a JSON string "x,y,z" instead of the default
// {"X": ..., "Y": ..., "Z": ...} object form. Mirrors
// MX.TableBoard.TBGHexLocationConverter (Newtonsoft) which formats via
// string.Format("{0},{1},{2}", x, y, z) on write and parses the same shape on read.
type tbgHexLocationConverterFieldHandler struct{}

func (tbgHexLocationConverterFieldHandler) Name() string { return "TBGHexLocationConverter" }

func (tbgHexLocationConverterFieldHandler) Wrap(baseName, goType string) (string, Result, error) {
	if goType != "HexLocation" {
		return "", Result{}, fmt.Errorf("TBGHexLocationConverter: unsupported Go type %q (expected HexLocation)", goType)
	}

	wrapper := baseName + "Hex"

	var b strings.Builder
	fmt.Fprintf(&b, "type %s %s\n\n", wrapper, goType)

	fmt.Fprintf(&b, "func (v %s) MarshalJSON() ([]byte, error) {\n", wrapper)
	b.WriteString("\tout, err := json.Marshal(fmt.Sprintf(\"%d,%d,%d\", v.X, v.Y, v.Z))\n")
	b.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn nil, fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	b.WriteString("\t}\n")
	b.WriteString("\treturn out, nil\n")
	b.WriteString("}\n\n")

	fmt.Fprintf(&b, "func (v *%s) UnmarshalJSON(data []byte) error {\n", wrapper)
	b.WriteString("\tvar s string\n")
	b.WriteString("\tif err := json.Unmarshal(data, &s); err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	b.WriteString("\t}\n")
	b.WriteString("\tparts := strings.Split(s, \",\")\n")
	b.WriteString("\tif len(parts) != 3 {\n")
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"%s: expected 3 components, got %%d in %%q\", len(parts), s)\n", wrapper)
	b.WriteString("\t}\n")
	b.WriteString("\tdst := [3]*int32{&v.X, &v.Y, &v.Z}\n")
	b.WriteString("\tfor i, p := range parts {\n")
	b.WriteString("\t\tn, err := strconv.ParseInt(strings.TrimSpace(p), 10, 32)\n")
	b.WriteString("\t\tif err != nil {\n")
	fmt.Fprintf(&b, "\t\t\treturn fmt.Errorf(\"%s: parse component %%d: %%w\", i, err)\n", wrapper)
	b.WriteString("\t\t}\n")
	b.WriteString("\t\t*dst[i] = int32(n)\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn nil\n}\n")

	return wrapper, Result{
		Code:    b.String(),
		Imports: []string{"encoding/json", "fmt", "strconv", "strings"},
	}, nil
}

func init() {
	registerField(tbgHexLocationConverterFieldHandler{})
}

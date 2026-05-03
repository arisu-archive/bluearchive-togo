package jsonconv

import (
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// killLogCollectionHandler emits MX.Logic.Battles.Summary.KillLogCollection
// as a slice of *KillLog (the natural source-side shape — Collection<KillLog>),
// while the wire form is a flattened map { "<EntityId.UniqueId>": Frame, ... }
// per the C# KillLogCollectionConverter. Element pointer matches the tool's
// reference-type convention.
//
// JSON object keys must be string per spec, so EntityId.UniqueId is stringified.
// Map round-trip loses original list order; acceptable because each EntityId is
// unique per kill (no merge collisions).
type killLogCollectionHandler struct{}

func (killLogCollectionHandler) Name() string { return "KillLogCollectionConverter" }

func (killLogCollectionHandler) Emit(class *types.ClassInfo) (Result, error) {
	name := class.Name
	var b strings.Builder
	fmt.Fprintf(&b, "type %s []*KillLog\n\n", name)

	fmt.Fprintf(&b, "func (c %s) MarshalJSON() ([]byte, error) {\n", name)
	b.WriteString("\tm := make(map[string]int32, len(c))\n")
	b.WriteString("\tfor _, k := range c {\n")
	b.WriteString("\t\tif k == nil || k.EntityId == nil {\n")
	b.WriteString("\t\t\tcontinue\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tm[strconv.Itoa(int(k.EntityId.UniqueId))] = k.Frame\n")
	b.WriteString("\t}\n")
	b.WriteString("\tout, err := json.Marshal(m)\n")
	b.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn nil, fmt.Errorf(\"%s: %%w\", err)\n", name)
	b.WriteString("\t}\n")
	b.WriteString("\treturn out, nil\n")
	b.WriteString("}\n\n")

	fmt.Fprintf(&b, "func (c *%s) UnmarshalJSON(data []byte) error {\n", name)
	b.WriteString("\tvar m map[string]int32\n")
	b.WriteString("\tif err := json.Unmarshal(data, &m); err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"%s: %%w\", err)\n", name)
	b.WriteString("\t}\n")
	b.WriteString("\tout := make([]*KillLog, 0, len(m))\n")
	b.WriteString("\tfor k, v := range m {\n")
	b.WriteString("\t\tid, err := strconv.Atoi(k)\n")
	b.WriteString("\t\tif err != nil {\n")
	fmt.Fprintf(&b, "\t\t\treturn fmt.Errorf(\"%s: parse key %%q: %%w\", k, err)\n", name)
	b.WriteString("\t\t}\n")
	b.WriteString("\t\t//nolint:gosec // It is safe to convert int to int32 here because the input is from a JSON map key which is a string representation of an integer.\n")
	b.WriteString("\t\tout = append(out, &KillLog{Frame: v, EntityId: &EntityId{UniqueId: int32(id)}})\n")
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\t*c = %s(out)\n", name)
	b.WriteString("\treturn nil\n")
	b.WriteString("}\n")

	return Result{
		Code:    b.String(),
		Imports: []string{"encoding/json", "fmt", "strconv"},
	}, nil
}

func init() {
	register(killLogCollectionHandler{})
}

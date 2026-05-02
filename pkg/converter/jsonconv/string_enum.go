package jsonconv

import (
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// stringEnumHandler emits a string-typed enum for types annotated with
// [JsonConverter(typeof(StringEnumConverter))]. The wire format uses the
// member name as the string value.
type stringEnumHandler struct{}

func (stringEnumHandler) Name() string { return "StringEnumConverter" }

func (stringEnumHandler) Emit(class *types.ClassInfo) (Result, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "type %s string\n", class.Name)

	if len(class.EnumValues) > 0 {
		b.WriteString("\nconst (\n")
		for _, v := range class.EnumValues {
			fmt.Fprintf(&b, "\t%s_%s %s = \"%s\"\n",
				class.Name, v.Name, class.Name, v.Name)
		}
		b.WriteString(")\n")
	}
	return Result{Code: b.String()}, nil
}

func init() {
	register(stringEnumHandler{})
}

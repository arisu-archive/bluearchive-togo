package csharp_test

import (
	"reflect"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

func TestParseLiteralReturnsLanguageNeutralValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  csharp.Literal
	}{
		{name: "null", input: "null", want: csharp.Literal{Kind: csharp.LiteralNull, Raw: "null"}},
		{name: "boolean", input: "true", want: csharp.Literal{Kind: csharp.LiteralBool, Raw: "true", Value: "true"}},
		{name: "string", input: `"hello"`, want: csharp.Literal{Kind: csharp.LiteralString, Raw: `"hello"`, Value: "hello"}},
		{name: "rune", input: `'x'`, want: csharp.Literal{Kind: csharp.LiteralRune, Raw: `'x'`, Value: "x"}},
		{name: "integer suffix", input: "42UL", want: csharp.Literal{Kind: csharp.LiteralInteger, Raw: "42UL", Value: "42"}},
		{name: "leading-zero decimal", input: "08", want: csharp.Literal{Kind: csharp.LiteralInteger, Raw: "08", Value: "8"}},
		{name: "hex integer", input: "0x2A", want: csharp.Literal{Kind: csharp.LiteralInteger, Raw: "0x2A", Value: "42"}},
		{name: "hex digit F", input: "0xFF_FF", want: csharp.Literal{Kind: csharp.LiteralInteger, Raw: "0xFF_FF", Value: "65535"}},
		{name: "hex digit E", input: "0xFACE", want: csharp.Literal{Kind: csharp.LiteralInteger, Raw: "0xFACE", Value: "64206"}},
		{name: "real suffix", input: "0.5f", want: csharp.Literal{Kind: csharp.LiteralFloat, Raw: "0.5f", Value: "0.5"}},
		{
			name:  "enum member",
			input: "DisplayMode.Active",
			want: csharp.Literal{
				Kind:       csharp.LiteralEnum,
				Raw:        "DisplayMode.Active",
				EnumType:   "DisplayMode",
				EnumMember: "Active",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := csharp.ParseLiteral(tt.input)
			if err != nil {
				t.Fatalf("ParseLiteral(%q) error = %v", tt.input, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseLiteral(%q) = %#v, want %#v", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseLiteralRejectsUnsupportedExpressions(t *testing.T) {
	t.Parallel()

	for _, input := range []string{"", "new Value()", "1__0", "Mode."} {
		if _, err := csharp.ParseLiteral(input); err == nil {
			t.Errorf("ParseLiteral(%q) error = nil, want non-nil", input)
		}
	}
}

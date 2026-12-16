package types

import (
	"reflect"
	"testing"
)

func TestParseLiteralReturnsLanguageNeutralValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  Literal
	}{
		{name: "null", input: "null", want: Literal{Kind: LiteralNull, Raw: "null"}},
		{name: "boolean", input: "true", want: Literal{Kind: LiteralBool, Raw: "true", Value: "true"}},
		{name: "string", input: `"hello"`, want: Literal{Kind: LiteralString, Raw: `"hello"`, Value: "hello"}},
		{name: "integer suffix", input: "42UL", want: Literal{Kind: LiteralInteger, Raw: "42UL", Value: "42"}},
		{name: "leading-zero decimal", input: "08", want: Literal{Kind: LiteralInteger, Raw: "08", Value: "8"}},
		{name: "hex integer", input: "0x2A", want: Literal{Kind: LiteralInteger, Raw: "0x2A", Value: "42"}},
		{name: "hex digit F", input: "0xFF_FF", want: Literal{Kind: LiteralInteger, Raw: "0xFF_FF", Value: "65535"}},
		{name: "hex digit E", input: "0xFACE", want: Literal{Kind: LiteralInteger, Raw: "0xFACE", Value: "64206"}},
		{name: "real suffix", input: "0.5f", want: Literal{Kind: LiteralFloat, Raw: "0.5f", Value: "0.5"}},
		{
			name:  "enum member",
			input: "DisplayMode.Active",
			want: Literal{
				Kind:       LiteralEnum,
				Raw:        "DisplayMode.Active",
				EnumType:   "DisplayMode",
				EnumMember: "Active",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseLiteral(tt.input)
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
		if _, err := ParseLiteral(input); err == nil {
			t.Errorf("ParseLiteral(%q) error = nil, want non-nil", input)
		}
	}
}

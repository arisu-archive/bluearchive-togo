package types

import (
	"reflect"
	"testing"
)

func TestParseTypeExprPreservesNestedCSharpTypeStructure(t *testing.T) {
	t.Parallel()

	got, err := ParseTypeExpr("Dictionary<string, List<int?[]>>")
	if err != nil {
		t.Fatalf("ParseTypeExpr() error = %v", err)
	}

	want := TypeExpr{
		Kind: TypeNamed,
		Name: "Dictionary",
		Arguments: []TypeExpr{
			{Kind: TypeNamed, Name: "string"},
			{
				Kind: TypeNamed,
				Name: "List",
				Arguments: []TypeExpr{
					{
						Kind: TypeArray,
						Element: &TypeExpr{
							Kind:    TypeNullable,
							Element: &TypeExpr{Kind: TypeNamed, Name: "int"},
						},
					},
				},
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseTypeExpr() = %#v, want %#v", got, want)
	}
}

func TestParseTypeExprAcceptsUnicodeIdentifiers(t *testing.T) {
	t.Parallel()

	got, err := ParseTypeExpr("MX.玩家.List<角色>")
	if err != nil {
		t.Fatalf("ParseTypeExpr() error = %v", err)
	}
	want := TypeExpr{
		Kind: TypeNamed,
		Name: "MX.玩家.List",
		Arguments: []TypeExpr{
			{Kind: TypeNamed, Name: "角色"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseTypeExpr() = %#v, want %#v", got, want)
	}
}

func TestParseTypeExprRejectsMalformedTypes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "missing argument", input: "List<>"},
		{name: "trailing comma", input: "Dictionary<string,>"},
		{name: "unbalanced generic", input: "List<Dictionary<string, int>"},
		{name: "unexpected suffix", input: "int!"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := ParseTypeExpr(tt.input); err == nil {
				t.Errorf("ParseTypeExpr(%q) error = nil, want non-nil", tt.input)
			}
		})
	}
}

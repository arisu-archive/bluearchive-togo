package csharp_test

import (
	"reflect"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

func TestParseTypeExprPreservesNestedCSharpTypeStructure(t *testing.T) {
	t.Parallel()

	got, err := csharp.ParseTypeExpr("Dictionary<string, List<int?[]>>")
	if err != nil {
		t.Fatalf("ParseTypeExpr() error = %v", err)
	}

	want := csharp.TypeExpr{
		Kind: csharp.TypeNamed,
		Name: "Dictionary",
		Arguments: []csharp.TypeExpr{
			{Kind: csharp.TypeNamed, Name: "string"},
			{
				Kind: csharp.TypeNamed,
				Name: "List",
				Arguments: []csharp.TypeExpr{
					{
						Kind: csharp.TypeArray,
						Element: &csharp.TypeExpr{
							Kind:    csharp.TypeNullable,
							Element: &csharp.TypeExpr{Kind: csharp.TypeNamed, Name: "int"},
						},
					},
				},
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseTypeExpr() = %#v, want %#v", got, want)
	}
	if gotStr, wantStr := got.String(), "Dictionary<string, List<int?[]>>"; gotStr != wantStr {
		t.Errorf("TypeExpr.String() = %q, want %q", gotStr, wantStr)
	}
}

func TestParseTypeExprAcceptsUnicodeIdentifiers(t *testing.T) {
	t.Parallel()

	got, err := csharp.ParseTypeExpr("MX.玩家.List<角色>")
	if err != nil {
		t.Fatalf("ParseTypeExpr() error = %v", err)
	}
	want := csharp.TypeExpr{
		Kind: csharp.TypeNamed,
		Name: "MX.玩家.List",
		Arguments: []csharp.TypeExpr{
			{Kind: csharp.TypeNamed, Name: "角色"},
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

			if _, err := csharp.ParseTypeExpr(tt.input); err == nil {
				t.Errorf("ParseTypeExpr(%q) error = nil, want non-nil", tt.input)
			}
		})
	}
}

func TestTypeExprHelpers(t *testing.T) {
	t.Parallel()

	shorthand, err := csharp.ParseTypeExpr("int?")
	if err != nil {
		t.Fatalf("ParseTypeExpr(int?) error = %v", err)
	}
	inner, ok := shorthand.UnwrapNullable()
	if !ok || inner.Name != "int" {
		t.Fatalf("UnwrapNullable(int?) = (%#v, %v), want (int, true)", inner, ok)
	}

	generic, err := csharp.ParseTypeExpr("System.Nullable<long>")
	if err != nil {
		t.Fatalf("ParseTypeExpr(System.Nullable<long>) error = %v", err)
	}
	inner, ok = generic.UnwrapNullable()
	if !ok || inner.Name != "long" {
		t.Fatalf("UnwrapNullable(System.Nullable<long>) = (%#v, %v), want (long, true)", inner, ok)
	}

	col, err := csharp.ParseTypeExpr("System.Collections.ObjectModel.KeyedCollection<int, Item>")
	if err != nil {
		t.Fatalf("ParseTypeExpr(KeyedCollection) error = %v", err)
	}
	if !col.IsGenericCollectionBase() {
		t.Error("KeyedCollection<int, Item>.IsGenericCollectionBase() = false, want true")
	}

	nonGeneric, err := csharp.ParseTypeExpr("Collection")
	if err != nil {
		t.Fatalf("ParseTypeExpr(Collection) error = %v", err)
	}
	if nonGeneric.IsGenericCollectionBase() {
		t.Error("Collection.IsGenericCollectionBase() = true, want false")
	}
}

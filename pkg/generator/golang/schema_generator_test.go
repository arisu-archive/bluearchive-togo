package golang

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
)

func TestGeneratorConsumesNormalizedSchema(t *testing.T) {
	t.Parallel()

	class := &types.ClassInfo{
		Name:      "Account",
		Namespace: "MX",
		Fields: []types.FieldInfo{
			{Name: "DisplayName", Type: "string", Modifiers: []string{"public"}},
		},
	}
	registry := types.NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	schema, err := types.BuildSchema([]*types.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}

	// Prove generation reads the normalized snapshot, not mutable parser metadata.
	class.Fields[0].Name = "MutatedAfterNormalization"
	artifacts, err := New(Config{PackageName: "models"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if got, want := New(Config{}).Name(), "go"; got != want {
		t.Errorf("Name() = %q, want %q", got, want)
	}

	content := artifactContent(t, artifacts, "Account.go")
	for _, want := range []string{"package models", "type Account struct", "DisplayName string"} {
		if !strings.Contains(content, want) {
			t.Errorf("Account.go does not contain %q\n%s", want, content)
		}
	}
	if strings.Contains(content, "MutatedAfterNormalization") {
		t.Errorf("Account.go used parser metadata mutated after BuildSchema()\n%s", content)
	}
}

func TestGeneratorRejectsNilSchema(t *testing.T) {
	t.Parallel()

	_, err := New(Config{PackageName: "models"}).Generate(nil)
	if err == nil {
		t.Fatal("Generate(nil) error = nil, want non-nil")
	}
}

func TestGeneratorConsumesNormalizedLiteralWithoutSourceText(t *testing.T) {
	t.Parallel()

	schema := &types.Schema{Declarations: []*types.Declaration{
		{
			Name: "Counter",
			Members: []types.Member{
				{
					Name: "Count",
					Type: types.TypeExpr{Kind: types.TypeNamed, Name: "int"},
					Default: &types.Literal{
						Kind:  types.LiteralInteger,
						Value: "8",
					},
				},
			},
		},
	}}

	artifacts, err := New(Config{PackageName: "models"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate(normalized literal) error = %v", err)
	}
	content := artifactContent(t, artifacts, "Counter.go")
	for _, want := range []string{
		"Count CounterCountDefault `json:\",omitzero\"`",
		"return s == CounterCountDefault(8)",
		"Count: CounterCountDefault(8)",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("Generate(normalized literal) output does not contain %q\n%s", want, content)
		}
	}
}

func artifactContent(t *testing.T, artifacts []generator.Artifact, path string) string {
	t.Helper()
	for _, artifact := range artifacts {
		if artifact.Path == path {
			content := string(artifact.Content)
			if _, err := parser.ParseFile(token.NewFileSet(), path, content, parser.AllErrors); err != nil {
				t.Fatalf("artifact %q is not valid Go: %v\n%s", path, err, content)
			}
			return content
		}
	}
	t.Fatalf("artifact %q not found in %#v", path, artifacts)
	return ""
}

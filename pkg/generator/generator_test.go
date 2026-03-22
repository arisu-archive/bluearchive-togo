package generator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/parser"
)

func createTestMapper() *types.Mapper {
	registry := types.NewRegistry()
	return types.NewMapper(registry, make(map[string]string), make(map[string]string))
}

func TestEnumGenerator_CanHandle(t *testing.T) {
	mapper := createTestMapper()
	gen := NewEnumGenerator(mapper)

	tests := []struct {
		name     string
		class    *types.ClassInfo
		expected bool
	}{
		{
			name: "enum class",
			class: &types.ClassInfo{
				Name:   "TestEnum",
				IsEnum: true,
			},
			expected: true,
		},
		{
			name: "regular class",
			class: &types.ClassInfo{
				Name:   "TestClass",
				IsEnum: false,
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := gen.CanHandle(tt.class)
			if result != tt.expected {
				t.Errorf("CanHandle() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestEnumGenerator_Generate(t *testing.T) {
	mapper := createTestMapper()
	gen := NewEnumGenerator(mapper)

	class := &types.ClassInfo{
		Name:   "TestEnum",
		IsEnum: true,
		EnumValues: []types.EnumValue{
			{Name: "Value1", Value: "0"},
			{Name: "Value2", Value: "1"},
			{Name: "Value3", Value: "5"},
		},
	}

	code, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if len(code.Imports) > 0 {
		t.Errorf("Generate() imports = %v, expected nil or empty", code.Imports)
	}

	expectedSubstrings := []string{
		"type TestEnum int32",
		"TestEnum_Value1 TestEnum = 0",
		"TestEnum_Value2 TestEnum = 1",
		"TestEnum_Value3 TestEnum = 5",
	}

	for _, substr := range expectedSubstrings {
		if !strings.Contains(code.Code, substr) {
			t.Errorf("Generate() code does not contain expected substring: %s", substr)
		}
	}
}

func TestEnumGenerator_GenerateStringEnum(t *testing.T) {
	mapper := createTestMapper()
	gen := NewEnumGenerator(mapper)

	class := &types.ClassInfo{
		Name:         "GroupTag",
		IsEnum:       true,
		IsStringEnum: true,
		EnumValues: []types.EnumValue{
			{Name: "None", Value: "0"},
			{Name: "Group01", Value: "1"},
			{Name: "Group02", Value: "2"},
		},
	}

	code, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if len(code.Imports) > 0 {
		t.Errorf("Generate() imports = %v, expected nil or empty", code.Imports)
	}

	expectedSubstrings := []string{
		"type GroupTag string",
		`GroupTag_None GroupTag = "None"`,
		`GroupTag_Group01 GroupTag = "Group01"`,
		`GroupTag_Group02 GroupTag = "Group02"`,
	}

	for _, substr := range expectedSubstrings {
		if !strings.Contains(code.Code, substr) {
			t.Errorf("Generate() code does not contain expected substring: %s\nGot:\n%s", substr, code.Code)
		}
	}

	// Ensure no int32 appears
	if strings.Contains(code.Code, "int32") {
		t.Errorf("Generate() string enum should not contain int32, got:\n%s", code.Code)
	}
}

func TestStructGenerator_CanHandle(t *testing.T) {
	mapper := createTestMapper()
	gen := NewStructGenerator(mapper, false, false)

	tests := []struct {
		name     string
		class    *types.ClassInfo
		expected bool
	}{
		{
			name: "regular class",
			class: &types.ClassInfo{
				Name:   "TestClass",
				IsEnum: false,
			},
			expected: true,
		},
		{
			name: "enum class",
			class: &types.ClassInfo{
				Name:   "TestEnum",
				IsEnum: true,
			},
			expected: false,
		},
		{
			name: "keyed collection class",
			class: &types.ClassInfo{
				Name:      "TestCollection",
				IsEnum:    false,
				BaseTypes: []string{"KeyedCollection<int, string>"},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := gen.CanHandle(tt.class)
			if result != tt.expected {
				t.Errorf("CanHandle() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestKeyedCollectionGenerator_CanHandle(t *testing.T) {
	mapper := createTestMapper()
	gen := NewKeyedCollectionGenerator(mapper)

	tests := []struct {
		name     string
		class    *types.ClassInfo
		expected bool
	}{
		{
			name: "keyed collection class",
			class: &types.ClassInfo{
				Name:      "TestCollection",
				BaseTypes: []string{"KeyedCollection<int, string>"},
			},
			expected: true,
		},
		{
			name: "regular class",
			class: &types.ClassInfo{
				Name:      "TestClass",
				BaseTypes: []string{"Object"},
			},
			expected: false,
		},
		{
			name: "class with no base types",
			class: &types.ClassInfo{
				Name: "TestClass",
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := gen.CanHandle(tt.class)
			if result != tt.expected {
				t.Errorf("CanHandle() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestFileAssembler_AssembleFile(t *testing.T) {
	mapper := createTestMapper()
	assembler := NewFileAssembler("testpkg", mapper)

	code := &GeneratedCode{
		Code: "type TestStruct struct {\n\tField1 string\n}\n",
		Imports: []string{
			"fmt",
			"strings",
		},
	}

	result := assembler.AssembleFile(code)

	expectedSubstrings := []string{
		"package testpkg",
		"import (",
		`"fmt"`,
		`"strings"`,
		"type TestStruct struct",
	}

	for _, substr := range expectedSubstrings {
		if !strings.Contains(result, substr) {
			t.Errorf("AssembleFile() result does not contain expected substring: %s", substr)
		}
	}

	// Verify package comes before imports
	pkgIdx := strings.Index(result, "package testpkg")
	importIdx := strings.Index(result, "import (")
	if pkgIdx == -1 || importIdx == -1 || pkgIdx > importIdx {
		t.Error("AssembleFile() package declaration should come before imports")
	}

	// Verify imports come before code
	codeIdx := strings.Index(result, "type TestStruct")
	if importIdx > codeIdx {
		t.Error("AssembleFile() imports should come before generated code")
	}
}

func TestGenerator_GenerateFile(t *testing.T) {
	mapper := createTestMapper()
	gen := NewGenerator(mapper, "testpkg")

	tests := []struct {
		name          string
		class         *types.ClassInfo
		expectError   bool
		expectStrings []string
	}{
		{
			name: "enum generation",
			class: &types.ClassInfo{
				Name:   "Status",
				IsEnum: true,
				EnumValues: []types.EnumValue{
					{Name: "Success", Value: "0"},
					{Name: "Failed", Value: "1"},
				},
			},
			expectError: false,
			expectStrings: []string{
				"package testpkg",
				"type Status int32",
				"Status_Success Status = 0",
			},
		},
		{
			name: "struct generation",
			class: &types.ClassInfo{
				Name:   "Person",
				IsEnum: false,
				Fields: []types.FieldInfo{
					{
						Name:      "name",
						Type:      "string",
						Modifiers: []string{"public"},
					},
				},
			},
			expectError: false,
			expectStrings: []string{
				"package testpkg",
				"type Person struct",
				"Name string",
			},
		},
		{
			name: "struct with DateTime field",
			class: &types.ClassInfo{
				Name:   "Event",
				IsEnum: false,
				Fields: []types.FieldInfo{
					{
						Name:      "timestamp",
						Type:      "DateTime",
						Modifiers: []string{"public"},
					},
				},
			},
			expectError: false,
			expectStrings: []string{
				"package testpkg",
				"type Event struct",
				"Timestamp MxTime",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := gen.GenerateFile(tt.class)

			if tt.expectError && err == nil {
				t.Error("GenerateFile() expected error but got none")
			}

			if !tt.expectError && err != nil {
				t.Errorf("GenerateFile() unexpected error: %v", err)
			}

			for _, substr := range tt.expectStrings {
				if !strings.Contains(result, substr) {
					t.Errorf("GenerateFile() result does not contain expected substring: %s\nGot:\n%s", substr, result)
				}
			}
		})
	}
}

func TestStructGenerator_JSONTags(t *testing.T) {
	mapper := createTestMapper()

	tests := []struct {
		name          string
		omitEmpty     bool
		omitZero      bool
		expectStrings []string
	}{
		{
			name:      "no JSON tags",
			omitEmpty: false,
			omitZero:  false,
			expectStrings: []string{
				"Name string\n",
				"Age int32\n",
			},
		},
		{
			name:      "with omitempty",
			omitEmpty: true,
			omitZero:  false,
			expectStrings: []string{
				"Name string `json:\",omitempty\"`",
				"Age int32 `json:\",omitempty\"`",
			},
		},
		{
			name:      "with omitzero",
			omitEmpty: false,
			omitZero:  true,
			expectStrings: []string{
				"Name string `json:\",omitzero\"`",
				"Age int32 `json:\",omitzero\"`",
			},
		},
		{
			name:      "with both omitempty and omitzero",
			omitEmpty: true,
			omitZero:  true,
			expectStrings: []string{
				"Name string `json:\",omitempty,omitzero\"`",
				"Age int32 `json:\",omitempty,omitzero\"`",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gen := NewStructGenerator(mapper, tt.omitEmpty, tt.omitZero)

			class := &types.ClassInfo{
				Name:      "Person",
				Namespace: "Test",
				IsEnum:    false,
				Fields: []types.FieldInfo{
					{
						Name:      "Name", // C# fields are typically PascalCase
						Type:      "string",
						Modifiers: []string{"public"},
					},
				},
				Properties: []types.PropertyInfo{
					{
						Name:      "Age", // C# properties are PascalCase
						Type:      "int",
						Modifiers: []string{"public"},
						HasGetter: true,
					},
				},
			}

			result, err := gen.Generate(class)
			if err != nil {
				t.Fatalf("Generate() error = %v", err)
			}

			for _, substr := range tt.expectStrings {
				if !strings.Contains(result.Code, substr) {
					t.Errorf("Generate() code does not contain expected substring: %s\nGot:\n%s", substr, result.Code)
				}
			}
		})
	}
}

func TestParser_PrivateJsonPropertyIncluded(t *testing.T) {
	// This test validates Newtonsoft.Json-like behavior:
	// private members are generally ignored unless annotated with [JsonProperty].

	cs := `
using Newtonsoft.Json;

namespace Test {
    public class Example {
        [JsonProperty]
        private long rawValue;

        private int ignored;

        public int PublicValue;
    }
}
`

	tmpDir := t.TempDir()
	csPath := filepath.Join(tmpDir, "example.cs")
	if err := os.WriteFile(csPath, []byte(cs), 0o600); err != nil {
		t.Fatalf("failed to write temp cs file: %v", err)
	}

	p := parser.NewParser()
	classes, err := p.ParseFile(context.Background(), csPath)
	if err != nil {
		t.Fatalf("ParseFile error = %v", err)
	}
	if len(classes) != 1 {
		t.Fatalf("expected 1 class, got %d", len(classes))
	}

	mapper := createTestMapper()
	gen := NewGenerator(mapper, "test")
	result, err := gen.GenerateFile(classes[0])
	if err != nil {
		t.Fatalf("GenerateFile error = %v", err)
	}

	// Included because of [JsonProperty]. In Go it must be exported for encoding/json,
	// but the JSON name should still be lowerCamel.
	if !strings.Contains(result, "RawValue int64") {
		t.Fatalf("expected generated code to include opted-in private field RawValue, got:\n%s", result)
	}
	// And it should have an explicit name in the json tag
	if !strings.Contains(result, "RawValue int64 `json:\"rawValue\"") && !strings.Contains(result, "RawValue int64 `json:\"rawValue,") {
		t.Fatalf("expected json tag to include explicit name 'rawValue' for RawValue, got:\n%s", result)
	}
	// Also include public field
	if !strings.Contains(result, "PublicValue int32") {
		t.Fatalf("expected generated code to include PublicValue, got:\n%s", result)
	}
	// Still skip other private fields
	if strings.Contains(result, "Ignored") {
		t.Fatalf("did not expect generated code to include private field Ignored, got:\n%s", result)
	}
}

func TestParser_InterfaceMembersImplicitlyPublic(t *testing.T) {
	cs := `
namespace Test {
    public interface ITBGItemInfo {
        long UniqueId { get; }
        int EncounterCount { get; }
		string GetItemDesc(string localizeEtcData);
    }
}
`

	tmpDir := t.TempDir()
	csPath := filepath.Join(tmpDir, "iface.cs")
	if err := os.WriteFile(csPath, []byte(cs), 0o600); err != nil {
		t.Fatalf("failed to write temp cs file: %v", err)
	}

	p := parser.NewParser()
	classes, err := p.ParseFile(context.Background(), csPath)
	if err != nil {
		t.Fatalf("ParseFile error = %v", err)
	}

	// Find the interface type (parser returns multiple types from one file)
	var iface *types.ClassInfo
	for _, c := range classes {
		if c.Name == "ITBGItemInfo" {
			iface = c
			break
		}
	}
	if iface == nil {
		t.Fatalf("expected to find ITBGItemInfo in parsed classes")
	}
	if !iface.IsInterface {
		t.Fatalf("expected ITBGItemInfo to be marked as interface")
	}

	mapper := createTestMapper()
	gen := NewGenerator(mapper, "test")
	result, err := gen.GenerateFile(iface)
	if err != nil {
		t.Fatalf("GenerateFile error = %v", err)
	}

	// Properties inside interface should be treated as public even without explicit modifiers.
	for _, want := range []string{
		"UniqueId int64",
		"EncounterCount int32",
	} {
		if !strings.Contains(result, want) {
			t.Fatalf("expected generated code to include %q, got:\n%s", want, result)
		}
	}
}

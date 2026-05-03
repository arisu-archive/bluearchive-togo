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

func TestGenerator_StringEnumViaJsonConverter(t *testing.T) {
	mapper := createTestMapper()
	gen := NewGenerator(mapper, "test")

	class := &types.ClassInfo{
		Name:          "GroupTag",
		IsEnum:        true,
		JsonConverter: "StringEnumConverter",
		EnumValues: []types.EnumValue{
			{Name: "None", Value: "0"},
			{Name: "Group01", Value: "1"},
			{Name: "Group02", Value: "2"},
		},
	}

	code, err := gen.GenerateFile(class)
	if err != nil {
		t.Fatalf("GenerateFile() error = %v", err)
	}

	expectedSubstrings := []string{
		"type GroupTag string",
		`GroupTag_None GroupTag = "None"`,
		`GroupTag_Group01 GroupTag = "Group01"`,
		`GroupTag_Group02 GroupTag = "Group02"`,
	}
	for _, substr := range expectedSubstrings {
		if !strings.Contains(code, substr) {
			t.Errorf("GenerateFile() does not contain expected substring: %s\nGot:\n%s", substr, code)
		}
	}
	if strings.Contains(code, "int32") {
		t.Errorf("string enum should not contain int32, got:\n%s", code)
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
		name             string
		omitEmpty        bool
		omitZero         bool
		expectStrings    []string
		notExpectStrings []string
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
			// string is now omittable (Go has no nil-string; "" is the closest
			// approximation to C# null). Aligns with DefaultValueHandling.Ignore.
			name:      "with omitempty - both string and value types get tag",
			omitEmpty: true,
			omitZero:  false,
			expectStrings: []string{
				"Name string `json:\",omitempty\"`",
				"Age int32 `json:\",omitempty\"`",
			},
		},
		{
			name:      "with omitzero - both string and value types get tag",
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
			for _, substr := range tt.notExpectStrings {
				if strings.Contains(result.Code, substr) {
					t.Errorf("Generate() code should NOT contain substring: %s\nGot:\n%s", substr, result.Code)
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

func TestShouldApplyOmitTags(t *testing.T) {
	registry := types.NewRegistry()
	// Register an enum type for lookup
	registry.Register(&types.ClassInfo{
		Name:      "MyEnum",
		Namespace: "Test",
		IsEnum:    true,
	})
	// Register a concrete class for lookup
	registry.Register(&types.ClassInfo{
		Name:      "SessionKey",
		Namespace: "Test",
		Properties: []types.PropertyInfo{
			{Name: "Token", Type: "string", Modifiers: []string{"public"}, HasGetter: true},
		},
	})

	tests := []struct {
		name      string
		csType    string
		namespace string
		expected  bool
	}{
		// Value types - should get omit tags
		{"int", "int", "Test", true},
		{"long", "long", "Test", true},
		{"bool", "bool", "Test", true},
		{"float", "float", "Test", true},
		{"double", "double", "Test", true},
		{"DateTime", "DateTime", "Test", true},
		{"TimeSpan", "TimeSpan", "Test", true},
		{"byte", "byte", "Test", true},
		{"char", "char", "Test", true},
		{"decimal", "decimal", "Test", true},
		{"enum type", "MyEnum", "Test", true},

		// Nullable types - should get omit tags
		{"nullable int", "int?", "Test", true},
		{"nullable string", "string?", "Test", true},
		{"nullable list", "List<int>?", "Test", true},
		{"Nullable<DateTime>", "Nullable<DateTime>", "Test", true},
		{"nullable dict", "Dictionary<string, int>?", "Test", true},

		// Reference class types - should get omit tags (inherently nullable in C#)
		{"known class", "SessionKey", "Test", true},

		// String-like reference types — Go's "" stands in for C# null (closest mapping)
		{"string", "string", "Test", true},
		{"object", "object", "Test", true},

		// Non-nullable collections - still NOT omitted (preserve [] / {} on the wire)
		{"List<int>", "List<int>", "Test", false},
		{"Dictionary<string,int>", "Dictionary<string, int>", "Test", false},
		{"array int[]", "int[]", "Test", false},
		{"unknown class", "SomeClass", "Test", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := shouldApplyOmitTags(tt.csType, registry, tt.namespace, nil)
			if result != tt.expected {
				t.Errorf("shouldApplyOmitTags(%q) = %v, expected %v", tt.csType, result, tt.expected)
			}
		})
	}
}

func TestStructGenerator_OmitTagsByType(t *testing.T) {
	registry := types.NewRegistry()
	// Register an enum for the test
	registry.Register(&types.ClassInfo{
		Name:      "StatusEnum",
		Namespace: "Test",
		IsEnum:    true,
	})
	mapper := types.NewMapper(registry, make(map[string]string), make(map[string]string))
	gen := NewStructGenerator(mapper, true, true)

	class := &types.ClassInfo{
		Name:      "MixedTypes",
		Namespace: "Test",
		IsEnum:    false,
		Fields: []types.FieldInfo{
			{Name: "Id", Type: "int", Modifiers: []string{"public"}},
			{Name: "Name", Type: "string", Modifiers: []string{"public"}},
			{Name: "Active", Type: "bool", Modifiers: []string{"public"}},
			{Name: "Score", Type: "long", Modifiers: []string{"public"}},
		},
		Properties: []types.PropertyInfo{
			{Name: "Items", Type: "List<int>", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "NullableId", Type: "int?", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "NullableName", Type: "string?", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "Status", Type: "StatusEnum", Modifiers: []string{"public"}, HasGetter: true},
		},
	}

	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	// Value types should have omit tags
	expectWithOmit := []string{
		"Id int32 `json:\",omitempty,omitzero\"`",
		"Active bool `json:\",omitempty,omitzero\"`",
		"Score int64 `json:\",omitempty,omitzero\"`",
	}
	for _, s := range expectWithOmit {
		if !strings.Contains(result.Code, s) {
			t.Errorf("expected value type to have omit tags: %s\nGot:\n%s", s, result.Code)
		}
	}

	// Nullable types should have omit tags
	expectNullableOmit := []string{
		"NullableId *int32 `json:\",omitempty,omitzero\"`",
		"NullableName *string `json:\",omitempty,omitzero\"`",
	}
	for _, s := range expectNullableOmit {
		if !strings.Contains(result.Code, s) {
			t.Errorf("expected nullable type to have omit tags: %s\nGot:\n%s", s, result.Code)
		}
	}

	// Enum types should have omit tags
	if !strings.Contains(result.Code, "Status StatusEnum `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected enum type to have omit tags\nGot:\n%s", result.Code)
	}

	// String now gets omit tags (Go "" ≈ C# null for serialization purposes).
	if !strings.Contains(result.Code, "Name string `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected string field to have omit tags\nGot:\n%s", result.Code)
	}
	// Non-nullable collections still serialize as `[]`/`{}` — no omit tag.
	if !strings.Contains(result.Code, "Items []int32\n") {
		t.Errorf("expected non-nullable List<int> to have no omit tags\nGot:\n%s", result.Code)
	}
}

func TestStructGenerator_SkipsAbstractTypedFields(t *testing.T) {
	registry := types.NewRegistry()
	// Register an abstract class
	registry.Register(&types.ClassInfo{
		Name:       "ResponsePacket",
		Namespace:  "MX.NetworkProtocol",
		IsAbstract: true,
		Properties: []types.PropertyInfo{
			{Name: "ServerTimeTicks", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	})
	// Register a concrete class
	registry.Register(&types.ClassInfo{
		Name:      "CafeGetInfoResponse",
		Namespace: "MX.NetworkProtocol",
		Properties: []types.PropertyInfo{
			{Name: "CafeId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	})

	mapper := types.NewMapper(registry, make(map[string]string), make(map[string]string))
	gen := NewStructGenerator(mapper, false, false)

	class := &types.ClassInfo{
		Name:      "AccountLoginSyncResponse",
		Namespace: "MX.NetworkProtocol",
		BaseTypes: []string{"ResponsePacket"},
		Properties: []types.PropertyInfo{
			// This field is typed as an abstract class — should be skipped
			{Name: "Responses", Type: "ResponsePacket", Modifiers: []string{"public"}, HasGetter: true},
			// This field is typed as a concrete class — should be included
			{Name: "CafeGetInfoResponse", Type: "CafeGetInfoResponse", Modifiers: []string{"public"}, HasGetter: true},
			// Normal value type — should be included
			{Name: "FriendCount", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}

	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	// Abstract-typed field should be skipped
	if strings.Contains(result.Code, "Responses") {
		t.Errorf("expected abstract-typed field 'Responses' to be skipped\nGot:\n%s", result.Code)
	}

	// Concrete class field should be present as pointer (reference type is nullable in C#)
	if !strings.Contains(result.Code, "CafeGetInfoResponse *CafeGetInfoResponse") {
		t.Errorf("expected concrete class field to be present as pointer\nGot:\n%s", result.Code)
	}

	// Value type field should be present
	if !strings.Contains(result.Code, "FriendCount int64") {
		t.Errorf("expected value type field to be present\nGot:\n%s", result.Code)
	}

	// Abstract class itself should still be usable as embedded base type
	if !strings.Contains(result.Code, "ResponsePacket\n") {
		t.Errorf("expected abstract base type to be embedded\nGot:\n%s", result.Code)
	}
}

func TestStructGenerator_ReferenceClassFieldsAsPointers(t *testing.T) {
	registry := types.NewRegistry()
	// Register a concrete class (SessionKey)
	registry.Register(&types.ClassInfo{
		Name:      "SessionKey",
		Namespace: "MX.GameLogic.DBModel",
		Properties: []types.PropertyInfo{
			{Name: "AccountServerId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "MxToken", Type: "string", Modifiers: []string{"public"}, HasGetter: true},
		},
	})
	// Register an enum (should NOT become pointer)
	registry.Register(&types.ClassInfo{
		Name:      "Protocol",
		Namespace: "MX.NetworkProtocol",
		IsEnum:    true,
	})
	// Register an interface (should NOT become pointer)
	registry.Register(&types.ClassInfo{
		Name:        "IPacket",
		Namespace:   "MX.NetworkProtocol",
		IsInterface: true,
	})

	mapper := types.NewMapper(registry, make(map[string]string), make(map[string]string))
	gen := NewStructGenerator(mapper, true, true)

	class := &types.ClassInfo{
		Name:      "BasePacket",
		Namespace: "MX.NetworkProtocol",
		Properties: []types.PropertyInfo{
			// Class type field — should become *SessionKey with omit tags
			{Name: "SessionKey", Type: "SessionKey", Modifiers: []string{"public"}, HasGetter: true},
			// Value type — should stay non-pointer
			{Name: "AccountId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
			// String — should stay non-pointer, no omit tags
			{Name: "Name", Type: "string", Modifiers: []string{"public"}, HasGetter: true},
			// List of class — elements should be pointers: []*SessionKey
			{Name: "Keys", Type: "List<SessionKey>", Modifiers: []string{"public"}, HasGetter: true},
			// Dictionary with class value — value should be pointer
			{Name: "KeyMap", Type: "Dictionary<string, SessionKey>", Modifiers: []string{"public"}, HasGetter: true},
			// Nullable class — should be *SessionKey (not **SessionKey)
			{Name: "OptionalKey", Type: "SessionKey?", Modifiers: []string{"public"}, HasGetter: true},
			// Array of class — elements should be pointers: []*SessionKey
			{Name: "KeyArray", Type: "SessionKey[]", Modifiers: []string{"public"}, HasGetter: true},
		},
	}

	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	// Class-typed field should be a pointer with omit tags
	if !strings.Contains(result.Code, "SessionKey *SessionKey `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected class-typed field to be pointer with omit tags\nGot:\n%s", result.Code)
	}

	// Value type should have omit tags but no pointer
	if !strings.Contains(result.Code, "AccountId int64 `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected value type field to have omit tags\nGot:\n%s", result.Code)
	}

	// String now gets omit tags ("" stands in for null) but stays non-pointer.
	if !strings.Contains(result.Code, "Name string `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected string field to have omit tags but no pointer\nGot:\n%s", result.Code)
	}

	// List<SessionKey> should have pointer elements: []*SessionKey
	if !strings.Contains(result.Code, "Keys []*SessionKey\n") {
		t.Errorf("expected List<class> to have pointer elements\nGot:\n%s", result.Code)
	}

	// Dictionary<string, SessionKey> — value should be pointer
	if !strings.Contains(result.Code, "KeyMap *mapx.OrderedMap[string, *SessionKey]") {
		t.Errorf("expected Dictionary<string, class> to have pointer value type\nGot:\n%s", result.Code)
	}

	// SessionKey? should be *SessionKey (not **SessionKey)
	if !strings.Contains(result.Code, "OptionalKey *SessionKey `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected nullable class to be single pointer\nGot:\n%s", result.Code)
	}

	// SessionKey[] should have pointer elements
	if !strings.Contains(result.Code, "KeyArray []*SessionKey\n") {
		t.Errorf("expected class array to have pointer elements\nGot:\n%s", result.Code)
	}
}

func TestParser_DetectsAbstractClass(t *testing.T) {
	cs := `
namespace MX.NetworkProtocol {
	public abstract class ResponsePacket {
		public long ServerTimeTicks { get; set; }
	}

	public class ConcreteResponse {
		public int Value { get; set; }
	}
}
`
	tmpDir := t.TempDir()
	csPath := filepath.Join(tmpDir, "response.cs")
	if err := os.WriteFile(csPath, []byte(cs), 0o600); err != nil {
		t.Fatalf("failed to write temp cs file: %v", err)
	}

	p := parser.NewParser()
	classes, err := p.ParseFile(context.Background(), csPath)
	if err != nil {
		t.Fatalf("ParseFile error = %v", err)
	}

	var abstractClass, concreteClass *types.ClassInfo
	for _, c := range classes {
		switch c.Name {
		case "ResponsePacket":
			abstractClass = c
		case "ConcreteResponse":
			concreteClass = c
		}
	}

	if abstractClass == nil {
		t.Fatal("expected to find ResponsePacket")
	}
	if !abstractClass.IsAbstract {
		t.Error("expected ResponsePacket to be marked as abstract")
	}

	if concreteClass == nil {
		t.Fatal("expected to find ConcreteResponse")
	}
	if concreteClass.IsAbstract {
		t.Error("expected ConcreteResponse to NOT be marked as abstract")
	}
}

func TestCollectionSubclass_NoPointerNoOmitTags(t *testing.T) {
	registry := types.NewRegistry()

	// Register RaidDamage as a concrete class (all value-type fields)
	registry.Register(&types.ClassInfo{
		Name:      "RaidDamage",
		Namespace: "MX.Logic.Data",
		Fields: []types.FieldInfo{
			{Name: "Index", Type: "int", Modifiers: []string{"public"}},
			{Name: "GivenDamage", Type: "long", Modifiers: []string{"public"}},
			{Name: "GivenGroggyPoint", Type: "long", Modifiers: []string{"public"}},
		},
	})

	// Register RaidDamageCollection as a KeyedCollection subclass.
	// Parser already strips [JsonIgnore] properties, so no public members remain.
	registry.Register(&types.ClassInfo{
		Name:      "RaidDamageCollection",
		Namespace: "MX.Logic.Data",
		BaseTypes: []string{"KeyedCollection<int, RaidDamage>"},
	})

	// Register RaidMemberDescription with a mix of value types, string, and a collection subclass field
	registry.Register(&types.ClassInfo{
		Name:      "RaidMemberDescription",
		Namespace: "MX.Logic.Data",
		Properties: []types.PropertyInfo{
			{Name: "AccountId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			{Name: "AccountName", Type: "string", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			{Name: "CharacterId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			{Name: "DamageCollection", Type: "RaidDamageCollection", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
		},
	})

	mapper := types.NewMapper(registry, make(map[string]string), make(map[string]string))

	// --- Test 1: KeyedCollectionGenerator produces a simple slice alias ---
	keyedGen := NewKeyedCollectionGenerator(mapper)

	raidDamageCollectionClass, _ := registry.LookupByName("RaidDamageCollection", "MX.Logic.Data")
	if !keyedGen.CanHandle(raidDamageCollectionClass) {
		t.Fatal("KeyedCollectionGenerator should handle RaidDamageCollection")
	}

	collResult, err := keyedGen.Generate(raidDamageCollectionClass)
	if err != nil {
		t.Fatalf("KeyedCollectionGenerator.Generate() error = %v", err)
	}

	// Should be a simple slice alias with pointer elements (RaidDamage is a concrete class)
	if !strings.Contains(collResult.Code, "type RaidDamageCollection []*RaidDamage") {
		t.Errorf("expected simple slice alias 'type RaidDamageCollection []*RaidDamage'\nGot:\n%s", collResult.Code)
	}
	// Should NOT have an Item struct (no public members after [JsonIgnore] filtering)
	if strings.Contains(collResult.Code, "Item") {
		t.Errorf("expected no Item struct for RaidDamageCollection\nGot:\n%s", collResult.Code)
	}

	// --- Test 2: StructGenerator for RaidMemberDescription ---
	structGen := NewStructGenerator(mapper, true, true)

	raidMemberClass, _ := registry.LookupByName("RaidMemberDescription", "MX.Logic.Data")
	structResult, err := structGen.Generate(raidMemberClass)
	if err != nil {
		t.Fatalf("StructGenerator.Generate() error = %v", err)
	}

	// Value types should have omit tags
	if !strings.Contains(structResult.Code, "AccountId int64 `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected AccountId to have omit tags\nGot:\n%s", structResult.Code)
	}
	if !strings.Contains(structResult.Code, "CharacterId int64 `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected CharacterId to have omit tags\nGot:\n%s", structResult.Code)
	}

	// String now gets omit tags ("" stands in for null).
	if !strings.Contains(structResult.Code, "AccountName string `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected AccountName to have omit tags\nGot:\n%s", structResult.Code)
	}

	// Collection subclass field: NO pointer prefix, NO omit tags
	if !strings.Contains(structResult.Code, "DamageCollection RaidDamageCollection\n") {
		t.Errorf("expected DamageCollection to have no pointer and no omit tags\nGot:\n%s", structResult.Code)
	}
	// Verify it's NOT a pointer
	if strings.Contains(structResult.Code, "*RaidDamageCollection") {
		t.Errorf("expected DamageCollection to NOT be a pointer type\nGot:\n%s", structResult.Code)
	}

	// --- Test 3: KeyedCollection with public members generates Item struct ---
	// RaidMemberCollection : KeyedCollection<long, RaidMemberDescription>
	// It HAS public properties (TotalDamage, RaidDamages) that are NOT [JsonIgnore],
	// so the generator should produce an Item struct embedding RaidMemberDescription (value, not pointer).
	registry.Register(&types.ClassInfo{
		Name:      "RaidMemberCollection",
		Namespace: "MX.Logic.Data",
		BaseTypes: []string{"KeyedCollection<long, RaidMemberDescription>"},
		Properties: []types.PropertyInfo{
			{Name: "TotalDamage", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "RaidDamages", Type: "IEnumerable<RaidDamage>", Modifiers: []string{"public"}, HasGetter: true},
		},
	})

	raidMemberCollectionClass, _ := registry.LookupByName("RaidMemberCollection", "MX.Logic.Data")
	if !keyedGen.CanHandle(raidMemberCollectionClass) {
		t.Fatal("KeyedCollectionGenerator should handle RaidMemberCollection")
	}

	memberCollResult, err := keyedGen.Generate(raidMemberCollectionClass)
	if err != nil {
		t.Fatalf("KeyedCollectionGenerator.Generate(RaidMemberCollection) error = %v", err)
	}

	// Item struct should embed RaidMemberDescription as value (Go embedding uses value types)
	if !strings.Contains(memberCollResult.Code, "type RaidMemberCollectionItem struct {") {
		t.Errorf("expected Item struct for RaidMemberCollection\nGot:\n%s", memberCollResult.Code)
	}
	if !strings.Contains(memberCollResult.Code, "\tRaidMemberDescription\n") {
		t.Errorf("expected embedded RaidMemberDescription (value, not pointer) in Item struct\nGot:\n%s", memberCollResult.Code)
	}

	// Properties should be present
	if !strings.Contains(memberCollResult.Code, "TotalDamage int64") {
		t.Errorf("expected TotalDamage int64 in Item struct\nGot:\n%s", memberCollResult.Code)
	}
	if !strings.Contains(memberCollResult.Code, "RaidDamages []*RaidDamage") {
		t.Errorf("expected RaidDamages []*RaidDamage in Item struct\nGot:\n%s", memberCollResult.Code)
	}

	// Collection type should preserve nullable class elements as pointers to Item.
	if !strings.Contains(memberCollResult.Code, "type RaidMemberCollection []*RaidMemberCollectionItem") {
		t.Errorf("expected 'type RaidMemberCollection []*RaidMemberCollectionItem'\nGot:\n%s", memberCollResult.Code)
	}

	// --- Test 4: Collection subclass WITH members used as a field type ---
	// RaidMemberCollection used as a field should get NO pointer, NO omit tags.
	registry.Register(&types.ClassInfo{
		Name:      "RaidBossGroup",
		Namespace: "MX.Logic.Data",
		Properties: []types.PropertyInfo{
			{Name: "GroupId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			{Name: "Members", Type: "RaidMemberCollection", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
		},
	})

	raidBossGroupClass, _ := registry.LookupByName("RaidBossGroup", "MX.Logic.Data")
	bossGroupResult, err := structGen.Generate(raidBossGroupClass)
	if err != nil {
		t.Fatalf("StructGenerator.Generate(RaidBossGroup) error = %v", err)
	}

	if !strings.Contains(bossGroupResult.Code, "GroupId int64 `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected GroupId to have omit tags\nGot:\n%s", bossGroupResult.Code)
	}
	if !strings.Contains(bossGroupResult.Code, "Members RaidMemberCollection\n") {
		t.Errorf("expected Members RaidMemberCollection with no pointer and no omit tags\nGot:\n%s", bossGroupResult.Code)
	}
	if strings.Contains(bossGroupResult.Code, "*RaidMemberCollection") {
		t.Errorf("expected Members to NOT be a pointer type\nGot:\n%s", bossGroupResult.Code)
	}
}

func TestForceOmitZeroForStructValueTypes(t *testing.T) {
	registry := types.NewRegistry()
	mapper := types.NewMapper(registry, nil, nil)
	// --omit-empty only; H2 should promote to omitzero for MxTime.
	gen := NewStructGenerator(mapper, true, false)

	class := &types.ClassInfo{
		Name: "WithTime", Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "When", Type: "DateTime", Modifiers: []string{"public"}},
			{Name: "Count", Type: "int", Modifiers: []string{"public"}},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if !strings.Contains(result.Code, "When MxTime `json:\",omitzero\"`") {
		t.Errorf("expected MxTime field to be tagged ,omitzero (omitempty no-op promoted)\nGot:\n%s", result.Code)
	}
	if !strings.Contains(result.Code, "Count int32 `json:\",omitempty\"`") {
		t.Errorf("expected ordinary int field to keep ,omitempty\nGot:\n%s", result.Code)
	}
}

func TestParser_DefaultValueAttribute(t *testing.T) {
	cs := `
namespace Test {
    public class Item {
        [System.ComponentModel.DefaultValue(-1)]
        public int Slot;

        [System.ComponentModel.DefaultValue("none")]
        public string Tag { get; set; }

        public int NoDefault;
    }
}
`
	tmpDir := t.TempDir()
	csPath := filepath.Join(tmpDir, "item.cs")
	if err := os.WriteFile(csPath, []byte(cs), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	classes, err := parser.NewParser().ParseFile(context.Background(), csPath)
	if err != nil {
		t.Fatalf("ParseFile error = %v", err)
	}
	var item *types.ClassInfo
	for _, c := range classes {
		if c.Name == "Item" {
			item = c
		}
	}
	if item == nil {
		t.Fatal("Item class not parsed")
	}
	var slot, noDefault *types.FieldInfo
	for i := range item.Fields {
		switch item.Fields[i].Name {
		case "Slot":
			slot = &item.Fields[i]
		case "NoDefault":
			noDefault = &item.Fields[i]
		}
	}
	if slot == nil || slot.DefaultValue == nil || *slot.DefaultValue != "-1" {
		t.Errorf("Slot.DefaultValue: want %q, got %v", "-1", slot)
	}
	if noDefault == nil || noDefault.DefaultValue != nil {
		t.Errorf("NoDefault should have nil DefaultValue, got %v", noDefault)
	}
	var tag *types.PropertyInfo
	for i := range item.Properties {
		if item.Properties[i].Name == "Tag" {
			tag = &item.Properties[i]
		}
	}
	if tag == nil || tag.DefaultValue == nil || *tag.DefaultValue != `"none"` {
		t.Errorf("Tag.DefaultValue: want %q, got %v", `"none"`, tag)
	}
}

func defaultPtr(s string) *string { return &s }

func TestDefaultValue_NumericField(t *testing.T) {
	mapper := types.NewMapper(types.NewRegistry(), nil, nil)
	gen := NewStructGenerator(mapper, true, true)

	class := &types.ClassInfo{
		Name:      "Slot",
		Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "Index", Type: "int", Modifiers: []string{"public"}, DefaultValue: defaultPtr("-1")},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	wantContains := []string{
		"Index SlotIndexDefault `json:\",omitzero\"`",
		"type SlotIndexDefault int32",
		"func (s SlotIndexDefault) IsZero() bool {\n\treturn s == SlotIndexDefault(-1)\n}",
		"func (x *Slot) UnmarshalJSON(data []byte) error",
		"v := aliasSlot{",
		"Index: SlotIndexDefault(-1),",
		"*x = Slot(v)",
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
	hasJSONImport := false
	for _, imp := range result.Imports {
		if imp == "encoding/json" {
			hasJSONImport = true
		}
	}
	if !hasJSONImport {
		t.Errorf("expected encoding/json import; got %v", result.Imports)
	}
}

func TestDefaultValue_StringField(t *testing.T) {
	mapper := types.NewMapper(types.NewRegistry(), nil, nil)
	gen := NewStructGenerator(mapper, true, true)

	class := &types.ClassInfo{
		Name:      "Tag",
		Namespace: "Test",
		Properties: []types.PropertyInfo{
			{Name: "Label", Type: "string", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: defaultPtr(`"none"`)},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	wantContains := []string{
		`Label TagLabelDefault ` + "`json:\",omitzero\"`",
		"type TagLabelDefault string",
		"func (s TagLabelDefault) IsZero() bool {\n\treturn s == TagLabelDefault(\"none\")\n}",
		`Label: TagLabelDefault("none"),`,
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
}

func TestDefaultValue_EnumMember(t *testing.T) {
	registry := types.NewRegistry()
	registry.Register(&types.ClassInfo{
		Name: "MyEnum", Namespace: "Test", IsEnum: true,
		EnumValues: []types.EnumValue{{Name: "None", Value: "0"}, {Name: "Other", Value: "1"}},
	})
	mapper := types.NewMapper(registry, nil, nil)
	gen := NewStructGenerator(mapper, true, true)

	class := &types.ClassInfo{
		Name:      "Wrap",
		Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "E", Type: "MyEnum", Modifiers: []string{"public"}, DefaultValue: defaultPtr("MyEnum.Other")},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	wantContains := []string{
		"E WrapEDefault `json:\",omitzero\"`",
		"type WrapEDefault MyEnum",
		"func (s WrapEDefault) IsZero() bool {\n\treturn s == WrapEDefault(MyEnum_Other)\n}",
		"E: WrapEDefault(MyEnum_Other),",
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
}

func TestDefaultValue_EnumMember_CrossPackage(t *testing.T) {
	registry := types.NewRegistry()
	// Enum lives in an external namespace mapped to a package.
	registry.Register(&types.ClassInfo{
		Name: "EchelonExtensionType", Namespace: "FlatData", IsEnum: true,
		EnumValues: []types.EnumValue{{Name: "None"}, {Name: "Base"}},
	})
	mappings := map[string]string{
		"FlatData": "github.com/arisu-archive/plana-flatbuffers/go/flatdata",
	}
	mapper := types.NewMapper(registry, mappings, nil)
	gen := NewStructGenerator(mapper, true, true)

	class := &types.ClassInfo{
		Name:      "EchelonPresetGroupDB",
		Namespace: "FlatData",
		Fields: []types.FieldInfo{
			{
				Name: "ExtensionType", Type: "EchelonExtensionType",
				Modifiers:    []string{"public"},
				DefaultValue: defaultPtr("EchelonExtensionType.Base"),
			},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	wantContains := []string{
		"ExtensionType EchelonPresetGroupDBExtensionTypeDefault `json:\",omitzero\"`",
		"type EchelonPresetGroupDBExtensionTypeDefault flatdata.EchelonExtensionType",
		"func (s EchelonPresetGroupDBExtensionTypeDefault) IsZero() bool {\n\treturn s == EchelonPresetGroupDBExtensionTypeDefault(flatdata.EchelonExtensionTypeBase)\n}",
		"ExtensionType: EchelonPresetGroupDBExtensionTypeDefault(flatdata.EchelonExtensionTypeBase),",
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
	hasFlatdata := false
	hasJSON := false
	for _, imp := range result.Imports {
		if imp == "github.com/arisu-archive/plana-flatbuffers/go/flatdata" {
			hasFlatdata = true
		}
		if imp == "encoding/json" {
			hasJSON = true
		}
	}
	if !hasFlatdata {
		t.Errorf("expected flatdata import, got %v", result.Imports)
	}
	if !hasJSON {
		t.Errorf("expected encoding/json import, got %v", result.Imports)
	}
}

func TestDefaultValue_MixedStruct(t *testing.T) {
	mapper := types.NewMapper(types.NewRegistry(), nil, nil)
	gen := NewStructGenerator(mapper, true, true)

	class := &types.ClassInfo{
		Name:      "Mix",
		Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "Slot", Type: "int", Modifiers: []string{"public"}, DefaultValue: defaultPtr("-1")},
			{Name: "Name", Type: "string", Modifiers: []string{"public"}}, // ordinary path
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if !strings.Contains(result.Code, "Slot MixSlotDefault `json:\",omitzero\"`") {
		t.Errorf("expected wrapper for Slot\nGot:\n%s", result.Code)
	}
	if !strings.Contains(result.Code, "Name string `json:\",omitempty,omitzero\"`") {
		t.Errorf("expected ordinary string field to keep its tag\nGot:\n%s", result.Code)
	}
}

func TestDefaultValue_StringEnumConverter_FieldOverride(t *testing.T) {
	registry := types.NewRegistry()
	registry.Register(&types.ClassInfo{
		Name: "MyEnum", Namespace: "Test", IsEnum: true,
		EnumValues: []types.EnumValue{{Name: "None"}, {Name: "Other"}},
	})
	mapper := types.NewMapper(registry, nil, nil)
	gen := NewStructGenerator(mapper, true, true)

	// H1: [JsonConverter(typeof(StringEnumConverter))] at the field level →
	// goType overridden to "string", synthetic default = "None" (0-th member).
	class := &types.ClassInfo{
		Name:      "Holder",
		Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "E", Type: "MyEnum", Modifiers: []string{"public"}, JsonConverter: "StringEnumConverter"},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	wantContains := []string{
		"E HolderEDefault `json:\",omitzero\"`",
		"type HolderEDefault string",
		"func (s HolderEDefault) IsZero() bool {\n\treturn s == HolderEDefault(\"None\")\n}",
		`E: HolderEDefault("None"),`,
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
}

func TestDefaultValue_StringEnumAtTypeLevel(t *testing.T) {
	registry := types.NewRegistry()
	// H6: enum is itself a string-enum (JsonConverter = "StringEnumConverter").
	registry.Register(&types.ClassInfo{
		Name: "Mode", Namespace: "Test", IsEnum: true, JsonConverter: "StringEnumConverter",
		EnumValues: []types.EnumValue{{Name: "Idle"}, {Name: "Active"}},
	})
	mapper := types.NewMapper(registry, nil, nil)
	gen := NewStructGenerator(mapper, true, true)

	class := &types.ClassInfo{
		Name:      "Holder",
		Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "M", Type: "Mode", Modifiers: []string{"public"}},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	wantContains := []string{
		"M HolderMDefault `json:\",omitzero\"`",
		"type HolderMDefault Mode",
		"func (s HolderMDefault) IsZero() bool {\n\treturn s == HolderMDefault(\"Idle\")\n}",
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
}
func TestDefaultValue_UnparseableLiteralReturnsError(t *testing.T) {
	mapper := types.NewMapper(types.NewRegistry(), nil, nil)
	gen := NewStructGenerator(mapper, true, true)
	class := &types.ClassInfo{
		Name: "Bad", Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "X", Type: "int", Modifiers: []string{"public"}, DefaultValue: defaultPtr("typeof(int)")},
		},
	}
	if _, err := gen.Generate(class); err == nil {
		t.Errorf("expected error for unsupported DefaultValue literal")
	}
}
// TestJsonPropertyArgs verifies that named args of [JsonProperty(...)] are
// honored end-to-end:
//   - PropertyName (positional + named) overrides the json tag wire name
//   - NullValueHandling.Ignore / DefaultValueHandling.Ignore upgrade omit flags
//   - NullValueHandling.Include / DefaultValueHandling.Include strip omit flags
//     and the [DefaultValue] wrapper
func TestJsonPropertyArgs(t *testing.T) {
	cases := []struct {
		name           string
		omitEmpty      bool
		omitZero       bool
		field          types.FieldInfo
		wantContains   []string
		wantNotContain []string
	}{
		{
			name:      "positional ctor name",
			omitEmpty: false,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "FieldA", Type: "int", Modifiers: []string{"public"},
				JsonName: strPtr("wire"),
			},
			wantContains: []string{"FieldA int32 `json:\"wire\"`"},
		},
		{
			name:      "PropertyName named arg",
			omitEmpty: false,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "FieldA", Type: "int", Modifiers: []string{"public"},
				JsonName: strPtr("wire"),
			},
			wantContains: []string{"FieldA int32 `json:\"wire\"`"},
		},
		{
			name:      "PropertyName overrides private+JsonProperty lowerCamel",
			omitEmpty: false,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "fieldA", Type: "int", Modifiers: []string{"private"},
				Tags:     []string{"JsonProperty"},
				JsonName: strPtr("wire"),
			},
			wantContains: []string{"FieldA int32 `json:\"wire\"`"},
			// must not fall back to lowerCamel of the C# identifier
			wantNotContain: []string{"\"fieldA\""},
		},
		{
			name:      "NullValueHandling.Ignore upgrades tag with global flags off",
			omitEmpty: false,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "FieldA", Type: "int", Modifiers: []string{"public"},
				JsonNullHandling: "Ignore",
			},
			wantContains: []string{"FieldA int32 `json:\",omitempty\"`"},
		},
		{
			name:      "NullValueHandling.Include strips tag even with --omit-empty",
			omitEmpty: true,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "FieldA", Type: "int", Modifiers: []string{"public"},
				JsonNullHandling: "Include",
			},
			wantContains:   []string{"FieldA int32\n"},
			wantNotContain: []string{"omitempty", "omitzero"},
		},
		{
			name:      "DefaultValueHandling.Ignore on plain field emits omitempty",
			omitEmpty: false,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "FieldA", Type: "int", Modifiers: []string{"public"},
				JsonDefaultHandling: "Ignore",
			},
			wantContains: []string{"FieldA int32 `json:\",omitempty\"`"},
		},
		{
			name:      "DefaultValueHandling.IgnoreAndPopulate triggers force-omit",
			omitEmpty: false,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "FieldA", Type: "int", Modifiers: []string{"public"},
				JsonDefaultHandling: "IgnoreAndPopulate",
			},
			wantContains: []string{"FieldA int32 `json:\",omitempty\"`"},
		},
		{
			name:      "DefaultValueHandling.Include drops the [DefaultValue] wrapper",
			omitEmpty: false,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "FieldA", Type: "int", Modifiers: []string{"public"},
				DefaultValue:        defaultPtr("-1"),
				JsonDefaultHandling: "Include",
			},
			// Plain int32 field, no wrapper, no omit flags.
			wantContains:   []string{"FieldA int32\n"},
			wantNotContain: []string{"omitzero", "wrapper", "Person_FieldA", "IsZero"},
		},
		{
			name:      "PropertyName + NullValueHandling.Ignore + DefaultValue still wraps",
			omitEmpty: false,
			omitZero:  false,
			field: types.FieldInfo{
				Name: "FieldA", Type: "int", Modifiers: []string{"public"},
				DefaultValue:     defaultPtr("-1"),
				JsonName:         strPtr("wire"),
				JsonNullHandling: "Ignore",
			},
			// Wrapper still emitted (NullValueHandling does not include — only the
			// DefaultValueHandling=Include path drops the wrapper). Tag uses wire name.
			wantContains: []string{"`json:\"wire,omitzero\"`"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mapper := createTestMapper()
			gen := NewStructGenerator(mapper, tc.omitEmpty, tc.omitZero)
			class := &types.ClassInfo{
				Name: "Person", Namespace: "Test",
				Fields: []types.FieldInfo{tc.field},
			}
			result, err := gen.Generate(class)
			if err != nil {
				t.Fatalf("Generate error = %v", err)
			}
			for _, want := range tc.wantContains {
				if !strings.Contains(result.Code, want) {
					t.Errorf("expected substring %q\nGot:\n%s", want, result.Code)
				}
			}
			for _, notWant := range tc.wantNotContain {
				if strings.Contains(result.Code, notWant) {
					t.Errorf("did not expect substring %q\nGot:\n%s", notWant, result.Code)
				}
			}
		})
	}
}

// TestParser_JsonPropertyNamedArgs exercises the parser end of the pipeline:
// real C# source goes in, the generated Go struct must show the override applied.
func TestParser_JsonPropertyNamedArgs(t *testing.T) {
	cs := `
using Newtonsoft.Json;
using System.ComponentModel;

namespace Test {
    public class Example {
        [JsonProperty("wire1")]
        public int FieldA;

        [JsonProperty(PropertyName = "wire2")]
        public int FieldB;

        [JsonProperty("wire3", Order = 1)]
        public int FieldC;

        [JsonProperty(PropertyName = "wire4")]
        private int fieldD;

        [JsonProperty(NullValueHandling = NullValueHandling.Ignore)]
        public int FieldE;

        [JsonProperty(DefaultValueHandling = DefaultValueHandling.Include)]
        [DefaultValue(-1)]
        public int FieldF;
    }
}
`
	tmpDir := t.TempDir()
	csPath := filepath.Join(tmpDir, "example.cs")
	if err := os.WriteFile(csPath, []byte(cs), 0o600); err != nil {
		t.Fatalf("write temp cs: %v", err)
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
	wantContains := []string{
		"FieldA int32 `json:\"wire1\"`",
		"FieldB int32 `json:\"wire2\"`",
		"FieldC int32 `json:\"wire3\"`",
		"FieldD int32 `json:\"wire4\"`",
		"FieldE int32 `json:\",omitempty\"`",
		// Include drops the wrapper; plain int32 with no flags.
		"FieldF int32\n",
	}
	for _, w := range wantContains {
		if !strings.Contains(result, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result)
		}
	}
	wantNot := []string{
		// Include must not produce a wrapper type.
		"Example_FieldF",
		// PropertyName must override the lowerCamel fallback.
		"\"fieldD\"",
	}
	for _, w := range wantNot {
		if strings.Contains(result, w) {
			t.Errorf("did not expect substring %q\nGot:\n%s", w, result)
		}
	}
}


func TestKillLogCollection_CustomConverter(t *testing.T) {
	mapper := createTestMapper()
	gen := NewGenerator(mapper, "test")

	class := &types.ClassInfo{
		Name:          "KillLogCollection",
		Namespace:     "MX.Logic.Battles.Summary",
		BaseTypes:     []string{"Collection<KillLog>"},
		JsonConverter: "KillLogCollectionConverter",
	}

	code, err := gen.GenerateFile(class)
	if err != nil {
		t.Fatalf("GenerateFile() error = %v", err)
	}

	wantContains := []string{
		"type KillLogCollection []*KillLog",
		"func (c KillLogCollection) MarshalJSON() ([]byte, error) {",
		"m := make(map[string]int32, len(c))",
		"m[strconv.Itoa(int(k.EntityId.UniqueId))] = k.Frame",
		"func (c *KillLogCollection) UnmarshalJSON(data []byte) error {",
		"out = append(out, &KillLog{Frame: v, EntityId: &EntityId{UniqueId: int32(id)}})",
		"\"encoding/json\"",
		"\"fmt\"",
		"\"strconv\"",
	}
	for _, w := range wantContains {
		if !strings.Contains(code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, code)
		}
	}

	// Must NOT fall through to CollectionGenerator (which would emit a plain alias).
	if strings.Contains(code, "type KillLogCollection = ") {
		t.Errorf("converter handler should preempt collection emission, got:\n%s", code)
	}
}

func TestVectorConverter_FieldLevel(t *testing.T) {
	mapper := createTestMapper()
	gen := NewStructGenerator(mapper, false, false)

	class := &types.ClassInfo{
		Name:      "HexaTileMapCommand",
		Namespace: "MX.Campaign",
		Fields: []types.FieldInfo{
			{Name: "Rotate", Type: "Vector3", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	wantContains := []string{
		"Rotate HexaTileMapCommandRotateVec",
		"type HexaTileMapCommandRotateVec Vector3",
		"func (v HexaTileMapCommandRotateVec) MarshalJSON() ([]byte, error) {",
		"out, err := json.Marshal([3]float32{v.X, v.Y, v.Z})",
		"func (v *HexaTileMapCommandRotateVec) UnmarshalJSON(data []byte) error {",
		"var a [3]float32",
		"v.X = a[0]",
		"v.Y = a[1]",
		"v.Z = a[2]",
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}

	wantImports := map[string]bool{"encoding/json": false, "fmt": false}
	for _, imp := range result.Imports {
		if _, ok := wantImports[imp]; ok {
			wantImports[imp] = true
		}
	}
	for imp, seen := range wantImports {
		if !seen {
			t.Errorf("expected import %q in imports %v", imp, result.Imports)
		}
	}
}

func TestVectorConverter_Vector2And4(t *testing.T) {
	mapper := createTestMapper()
	gen := NewStructGenerator(mapper, false, false)

	class := &types.ClassInfo{
		Name:      "Holder",
		Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "P", Type: "Vector2", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
			{Name: "Q", Type: "Vector4", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	wantContains := []string{
		"out, err := json.Marshal([2]float32{v.X, v.Y})",
		"out, err := json.Marshal([4]float32{v.X, v.Y, v.Z, v.W})",
		"type HolderPVec Vector2",
		"type HolderQVec Vector4",
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
}

func TestJsonStringConverter_FieldLevel(t *testing.T) {
	mapper := createTestMapper()
	gen := NewStructGenerator(mapper, false, false)

	// Use a primitive-mapped type so the test does not depend on the
	// Dictionary→OrderedMap mapper convention.
	class := &types.ClassInfo{
		Name:      "Outer",
		Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "Payload", Type: "long", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	wantContains := []string{
		"Payload OuterPayloadStr",
		"type OuterPayloadStr int64",
		"inner, err := json.Marshal((*int64)(&v))",
		"out, err := json.Marshal(string(inner))",
		"json.Unmarshal([]byte(s), (*int64)(v))",
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
}

func TestJsonStringConverter_PointerFieldRestoresPointer(t *testing.T) {
	registry := types.NewRegistry()
	registry.Register(&types.ClassInfo{
		Name: "Inner", Namespace: "Test",
		Properties: []types.PropertyInfo{
			{Name: "X", Type: "int", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
		},
	})
	mapper := types.NewMapper(registry, nil, nil)
	gen := NewStructGenerator(mapper, false, false)

	class := &types.ClassInfo{
		Name:      "Outer",
		Namespace: "Test",
		Fields: []types.FieldInfo{
			{Name: "Ref", Type: "Inner", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	// Reference type maps to *Inner; wrapper alias must operate on the value
	// type and the field should be *wrapper to keep nullability.
	wantContains := []string{
		"Ref *OuterRefStr",
		"type OuterRefStr Inner",
		"inner, err := json.Marshal((*Inner)(&v))",
	}
	for _, w := range wantContains {
		if !strings.Contains(result.Code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, result.Code)
		}
	}
}

func TestTBGEncounterDB_PreProcessor_RewritesRwd(t *testing.T) {
	registry := types.NewRegistry()
	base := &types.ClassInfo{
		Name:          "TBGEncounterDB",
		Namespace:     "MX.TableBoard",
		IsAbstract:    true,
		JsonConverter: "TBGEncounterDBConverter",
		Properties: []types.PropertyInfo{
			{Name: "RewardUniqueIdByIndex", Type: "Dictionary<int, long>", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			{Name: "EncounterId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
		},
	}
	registry.Register(base)
	mapper := types.NewMapper(registry, nil, nil)
	gen := NewGenerator(mapper, "test")

	code, err := gen.GenerateFile(base)
	if err != nil {
		t.Fatalf("GenerateFile() error = %v", err)
	}

	// rwd field must be rewritten to a JsonStringConverter wrapper. The mapper
	// resolves Dictionary<int, long> → *mapx.OrderedMap[int32, int64]; the
	// wrapper aliases the value type and the field carries the pointer.
	wantContains := []string{
		"RewardUniqueIdByIndex *TBGEncounterDBRewardUniqueIdByIndexStr",
		"type TBGEncounterDBRewardUniqueIdByIndexStr mapx.OrderedMap[int32, int64]",
		"out, err := json.Marshal(string(inner))",
	}
	for _, w := range wantContains {
		if !strings.Contains(code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, code)
		}
	}
}

func TestTBGEncounterDB_PostProcessor_EmitsPolyWrapper(t *testing.T) {
	registry := types.NewRegistry()
	registry.Register(&types.ClassInfo{
		Name: "TBGEncounterDB", Namespace: "MX.TableBoard",
		IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
		Properties: []types.PropertyInfo{
			{Name: "EncounterId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
		},
	})
	for _, sub := range []string{"TBGBattleEncounterDB", "TBGRandomEncounterDB", "TBGFacilityEncounterDB", "TBGTreasureBoxEncounterDB"} {
		registry.Register(&types.ClassInfo{
			Name: sub, Namespace: "MX.TableBoard",
			BaseTypes: []string{"TBGEncounterDB"},
			Properties: []types.PropertyInfo{
				{Name: "Stage", Type: "int", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			},
		})
	}
	mapper := types.NewMapper(registry, nil, nil)
	gen := NewGenerator(mapper, "test")

	base, _ := registry.Lookup("MX.TableBoard.TBGEncounterDB")
	code, err := gen.GenerateFile(base)
	if err != nil {
		t.Fatalf("GenerateFile() error = %v", err)
	}

	wantContains := []string{
		"type TBGEncounterDBPoly struct {",
		"Battle *TBGBattleEncounterDB",
		"Random *TBGRandomEncounterDB",
		"Facility *TBGFacilityEncounterDB",
		"TreasureBox *TBGTreasureBoxEncounterDB",
		"func (p TBGEncounterDBPoly) MarshalJSON() ([]byte, error) {",
		"func (p *TBGEncounterDBPoly) UnmarshalJSON(data []byte) error {",
		"case 1, 2:", // EnemyBoss + EnemyMinion → Battle
		"case 3:",
		"case 4:",
		"case 5:",
	}
	for _, w := range wantContains {
		if !strings.Contains(code, w) {
			t.Errorf("expected substring %q\nGot:\n%s", w, code)
		}
	}
}

func TestTBGEncounterDB_FieldHandler_AbstractFieldRescued(t *testing.T) {
	registry := types.NewRegistry()
	registry.Register(&types.ClassInfo{
		Name: "TBGEncounterDB", Namespace: "MX.TableBoard",
		IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
	})
	mapper := types.NewMapper(registry, nil, nil)
	gen := NewStructGenerator(mapper, false, false)

	class := &types.ClassInfo{
		Name:      "Holder",
		Namespace: "MX.TableBoard",
		Fields: []types.FieldInfo{
			{
				Name: "EncounterDB", Type: "TBGEncounterDB", Modifiers: []string{"public"},
				JsonConverter: "TBGEncounterDBConverter",
			},
		},
	}
	result, err := gen.Generate(class)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if !strings.Contains(result.Code, "EncounterDB TBGEncounterDBPoly") {
		t.Errorf("expected abstract field rescued to TBGEncounterDBPoly, got:\n%s", result.Code)
	}
}
func strPtr(s string) *string { return &s }

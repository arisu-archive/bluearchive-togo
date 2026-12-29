// Package csharp defines pure-Go C# source metadata, type expressions,
// literals, scoping rules, and the parsed type registry.
package csharp

import "strings"

// MemoryPackUnion represents one [MemoryPackUnion(tag, typeof(SubType))] attribute.
type MemoryPackUnion struct {
	Tag  uint16
	Type string
}

// Scope is the lexical location in C# source where a type name is referenced.
type Scope struct {
	Namespace string
	Class     string
	Usings    []string
}

// ClassInfo represents a parsed C# class, struct, interface, or enum.
type ClassInfo struct {
	Name                       string
	Namespace                  string
	Usings                     []string
	Attributes                 []string
	BaseTypes                  []string
	Fields                     []FieldInfo
	Properties                 []PropertyInfo
	Methods                    []MethodInfo
	EnumValues                 []EnumValue
	IsInterface                bool
	IsEnum                     bool
	IsStruct                   bool
	IsFlags                    bool
	EnumUnderlyingType         string // raw C# enum underlying type (e.g., "byte", "short"); "" defaults to "int".
	JsonConverter              string // short name from [JsonConverter(typeof(X))] at type level; "" if absent.
	IsAbstract                 bool   // abstract class — fields typed as abstract classes are skipped.
	IsMemoryPackable           bool
	MemoryPackGenerateType     string // "", "Object", "VersionTolerant", "CircularReference", "Collection", "NoGenerate".
	MemoryPackUnions           []MemoryPackUnion
	MemoryPackCustomFormatters []string
}

// FieldInfo represents a parsed C# field declaration.
type FieldInfo struct {
	Name                      string
	Type                      string
	Tags                      []string
	Attributes                []string
	Modifiers                 []string
	DeclOrder                 int
	DefaultValue              *string // raw C# literal from [DefaultValue(...)]; nil if absent.
	JsonConverter             string  // short name from field-level [JsonConverter(typeof(X))]; "" if absent.
	JsonIgnore                bool
	MemoryPackIgnore          bool
	MemoryPackInclude         bool
	HasMemoryPackOrder        bool
	MemoryPackOrder           int
	MemoryPackCustomFormatter string
	IsBackingField            bool
	BackingPropertyName       string

	// From [JsonProperty(...)] named args. Empty == not specified.
	JsonName            *string // PropertyName or positional ctor string; nil if absent.
	JsonNullHandling    string  // "", "Include", "Ignore".
	JsonDefaultHandling string  // "", "Include", "Ignore", "Populate", "IgnoreAndPopulate".
}

// EnumValue represents a single C# enum member.
type EnumValue struct {
	Name  string
	Value string // The literal value (e.g., "0", "1", "Success").
}

// PropertyInfo represents a parsed C# property declaration.
type PropertyInfo struct {
	Name                      string
	Type                      string
	Tags                      []string
	Attributes                []string
	Modifiers                 []string
	DeclOrder                 int
	HasGetter                 bool
	HasSetter                 bool
	DefaultValue              *string // raw C# literal from [DefaultValue(...)]; nil if absent.
	JsonConverter             string  // short name from field-level [JsonConverter(typeof(X))]; "" if absent.
	JsonIgnore                bool
	MemoryPackIgnore          bool
	MemoryPackInclude         bool
	HasMemoryPackOrder        bool
	MemoryPackOrder           int
	MemoryPackCustomFormatter string

	// From [JsonProperty(...)] named args. Empty == not specified.
	JsonName            *string // PropertyName or positional ctor string; nil if absent.
	JsonNullHandling    string  // "", "Include", "Ignore".
	JsonDefaultHandling string  // "", "Include", "Ignore", "Populate", "IgnoreAndPopulate".
}

// MethodInfo represents a parsed C# method signature.
type MethodInfo struct {
	Name       string
	ReturnType string
	Parameters []ParameterInfo
	Modifiers  []string
}

// ParameterInfo represents a single C# method parameter.
type ParameterInfo struct {
	Name string
	Type string
}

// collectionBasePrefixes lists the generic collection base type prefixes.
var collectionBasePrefixes = []string{
	"KeyedCollection<",
	"Collection<",
	"ObservableCollection<",
	"ReadOnlyCollection<",
	"ReadOnlyObservableCollection<",
}

// QualifiedName returns the registry key for c.
func (c *ClassInfo) QualifiedName() string {
	return QualifiedName(c.Namespace, c.Name)
}

// Scope returns the lexical scope of c.
func (c *ClassInfo) Scope() Scope {
	return Scope{
		Namespace: c.Namespace,
		Class:     c.Name,
		Usings:    c.Usings,
	}
}

// IsCollectionSubclass reports whether c directly extends a known collection base prefix.
func (c *ClassInfo) IsCollectionSubclass() bool {
	for _, baseType := range c.BaseTypes {
		for _, prefix := range collectionBasePrefixes {
			if strings.HasPrefix(baseType, prefix) {
				return true
			}
		}
	}
	return false
}

// HasSerializableMembers reports whether c has any members serialized by JSON targets.
func (c *ClassInfo) HasSerializableMembers() bool {
	for _, f := range c.Fields {
		if !f.JsonIgnore && !f.IsBackingField && IsSerializableMember(f.Modifiers, f.Tags) {
			return true
		}
	}
	for _, p := range c.Properties {
		if !p.JsonIgnore && p.HasGetter && IsSerializableMember(p.Modifiers, p.Tags) {
			return true
		}
	}
	return false
}

// QualifiedName builds the canonical registry key from namespace and type name.
func QualifiedName(namespace, name string) string {
	if namespace == "" {
		return "." + name
	}
	return namespace + "." + name
}

// Enclosing trims the last separator-delimited segment of name, returning "" when none exists.
func Enclosing(name, separator string) string {
	return name[:max(strings.LastIndex(name, separator), 0)]
}

// ShortName returns the unqualified identifier after the final dot in name.
func ShortName(name string) string {
	s := strings.TrimSpace(name)
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 {
		return s[idx+1:]
	}
	return s
}

// ShortAttributeName returns the unqualified attribute name without a trailing "Attribute" suffix.
func ShortAttributeName(name string) string {
	return strings.TrimSuffix(ShortName(name), "Attribute")
}

// IsSerializableMember reports whether a member is included in JSON serialization.
func IsSerializableMember(modifiers, tags []string) bool {
	public := false
	for _, mod := range modifiers {
		switch {
		case strings.EqualFold(mod, "static"), strings.EqualFold(mod, "event"):
			return false
		case strings.EqualFold(mod, "public"):
			public = true
		}
	}
	if public {
		return true
	}
	for _, tag := range tags {
		if strings.EqualFold(tag, "JsonProperty") {
			return true
		}
	}
	return false
}

// IsNonInstanceMember reports whether modifiers exclude a member from instance storage.
func IsNonInstanceMember(modifiers []string) bool {
	for _, mod := range modifiers {
		switch {
		case strings.EqualFold(mod, "static"),
			strings.EqualFold(mod, "const"),
			strings.EqualFold(mod, "event"),
			strings.EqualFold(mod, "override"):
			return true
		}
	}
	return false
}

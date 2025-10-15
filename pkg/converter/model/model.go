package model

// ClassInfo represents a C# class or interface
type ClassInfo struct {
	Name        string         // Class name (e.g., "AccountInfo")
	Namespace   string         // C# namespace (e.g., "MX.NetworkProtocol")
	BaseTypes   []string       // Base classes/interfaces
	Fields      []FieldInfo    // Field definitions
	Properties  []PropertyInfo // Property definitions
	Methods     []MethodInfo   // Method signatures (no bodies)
	IsInterface bool           // Interface vs class
	IsEnum      bool           // Enum type
}

// FieldInfo represents a field in a class
type FieldInfo struct {
	Name      string   // Field name
	Type      string   // C# type (e.g., "List<AccountInfo>")
	Tags      []string // Go struct tags
	Modifiers []string // public, private, static, etc.
}

// PropertyInfo represents a property in a class
type PropertyInfo struct {
	Name      string   // Property name
	Type      string   // C# type
	Modifiers []string // public, private, static, etc.
	HasGetter bool     // Has get accessor
	HasSetter bool     // Has set accessor
}

// MethodInfo represents a method signature
type MethodInfo struct {
	Name       string          // Method name
	ReturnType string          // Return type (empty for void)
	Parameters []ParameterInfo // Method parameters
	Modifiers  []string        // public, private, static, etc.
}

// ParameterInfo represents a method parameter
type ParameterInfo struct {
	Name string // Parameter name
	Type string // Parameter type
}

// FullyQualifiedName returns the fully qualified name of the class
func (c *ClassInfo) FullyQualifiedName() string {
	if c.Namespace == "" {
		return "." + c.Name // Global class with dot prefix
	}
	return c.Namespace + "." + c.Name
}

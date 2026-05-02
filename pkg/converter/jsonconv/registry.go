// Package jsonconv hosts internal handlers for C# [JsonConverter(typeof(X))]
// annotations. Each handler emits the Go type body (and optional MarshalJSON /
// UnmarshalJSON methods) appropriate for one specific Newtonsoft converter.
//
// Registration is compile-time via init(); there is no public registration API.
// To support a new converter, add a new handler file in this package and
// register it from its own init().
package jsonconv

import (
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// Result is what a Handler emits for one annotated class.
type Result struct {
	Code    string
	Imports []string
}

// Handler emits Go code for a class annotated with a specific JsonConverter.
type Handler interface {
	// Name returns the short C# converter name (e.g. "StringEnumConverter").
	Name() string

	// Emit produces the Go type body for the class. The caller is responsible
	// for assembling package + imports around it.
	Emit(class *types.ClassInfo) (Result, error)
}

// FieldHandler emits a per-field wrapper Go type plus its Marshal/Unmarshal
// methods for converters that apply at the field level (e.g. VectorConverter
// on a single Vector3 field). The caller picks a base name; the handler may
// derive the final wrapper name from it.
//
// A handler may also opt to only swap the field's Go type (returning an empty
// Result.Code) when the wrapper is a centrally-emitted shared type rather than
// a per-field one — see the TBGEncounterDB polymorphic wrapper.
type FieldHandler interface {
	// Name returns the short C# converter name (e.g. "VectorConverter").
	Name() string

	// Wrap produces the wrapper definition. baseName is "<Class><Field>" (PascalCase).
	// goType is the Go type the field would otherwise have used.
	// Returns the wrapper type name (used as the field's Go type) and the body.
	Wrap(baseName, goType string) (wrapperName string, res Result, err error)
}

// ClassPreProcessor mutates a ClassInfo before any TypeGenerator emits code
// for it. Intended for cross-cutting field-level injections that the parser
// cannot derive from C# attributes alone (e.g. a parent class's converter
// dictating that one of its fields must be JSON-stringified).
type ClassPreProcessor interface {
	// Name matches against ClassInfo.JsonConverter.
	Name() string

	// PreProcess may mutate class in place. The registry is provided so the
	// processor can also walk subclasses or related types.
	PreProcess(class *types.ClassInfo, registry *types.Registry) error
}

// ClassPostProcessor appends supplementary Go code after the default class
// generation. Used when a converter needs an extra type emitted alongside
// the class (e.g. a polymorphic wrapper type for an abstract base).
type ClassPostProcessor interface {
	// Name matches against ClassInfo.JsonConverter.
	Name() string

	// PostProcess returns code to append (and any extra imports). The
	// registry is provided so the processor can resolve subclasses.
	PostProcess(class *types.ClassInfo, registry *types.Registry) (Result, error)
}

// ClassDependencyExpander returns the FQN keys ("Namespace.Name") of classes
// that must be added to the reachability set when the parent class is
// reachable. Used for polymorphic converters whose post-processor emits a
// wrapper that names concrete subclasses — those subclasses must be emitted
// as separate Go files even though no field reference points at them.
type ClassDependencyExpander interface {
	// Name matches against ClassInfo.JsonConverter.
	Name() string

	// Dependencies returns FQN keys to enqueue for cross-reference walk.
	Dependencies(class *types.ClassInfo, registry *types.Registry) []string
}

var (
	handlers                 = map[string]Handler{}
	fieldHandlers            = map[string]FieldHandler{}
	classPreProcessors       = map[string]ClassPreProcessor{}
	classPostProcessors      = map[string]ClassPostProcessor{}
	classDependencyExpanders = map[string]ClassDependencyExpander{}
)

// register installs a class-level handler. Intended for use from package init().
func register(h Handler) {
	handlers[h.Name()] = h
}

// registerField installs a field-level handler. Intended for use from package init().
func registerField(h FieldHandler) {
	fieldHandlers[h.Name()] = h
}

// registerClassPreProcessor installs a class pre-processor. For init() use.
func registerClassPreProcessor(h ClassPreProcessor) {
	classPreProcessors[h.Name()] = h
}

// registerClassPostProcessor installs a class post-processor. For init() use.
func registerClassPostProcessor(h ClassPostProcessor) {
	classPostProcessors[h.Name()] = h
}

// registerClassDependencyExpander installs a dependency expander. For init() use.
func registerClassDependencyExpander(h ClassDependencyExpander) {
	classDependencyExpanders[h.Name()] = h
}

// Lookup returns the class-level handler for the given short converter name.
func Lookup(name string) (Handler, bool) {
	h, ok := handlers[name]
	return h, ok
}

// LookupField returns the field-level handler for the given short converter name.
func LookupField(name string) (FieldHandler, bool) {
	h, ok := fieldHandlers[name]
	return h, ok
}

// LookupClassPreProcessor returns the pre-processor for the given converter name.
func LookupClassPreProcessor(name string) (ClassPreProcessor, bool) {
	h, ok := classPreProcessors[name]
	return h, ok
}

// LookupClassPostProcessor returns the post-processor for the given converter name.
func LookupClassPostProcessor(name string) (ClassPostProcessor, bool) {
	h, ok := classPostProcessors[name]
	return h, ok
}

// LookupClassDependencyExpander returns the dependency expander for the given converter name.
func LookupClassDependencyExpander(name string) (ClassDependencyExpander, bool) {
	h, ok := classDependencyExpanders[name]
	return h, ok
}

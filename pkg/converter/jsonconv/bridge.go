package jsonconv

import (
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// init wires the types-package reachability hook into the jsonconv expander
// registry. Lives here (not in registry.go) so the dependency direction is
// obvious: types declares the hook variable; jsonconv populates it. Avoids
// the import cycle that would arise from types importing jsonconv directly.
func init() {
	types.ClassDependencyHook = func(class *types.ClassInfo, registry *types.Registry) []string {
		if class.JsonConverter == "" {
			return nil
		}
		h, ok := classDependencyExpanders[class.JsonConverter]
		if !ok {
			return nil
		}
		return h.Dependencies(class, registry)
	}
}

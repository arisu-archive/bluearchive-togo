package schema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

func orderDeclarations(
	declarations map[string]*Declaration,
	registry *csharp.Registry,
) ([]*Declaration, error) {
	keys := make([]string, 0, len(declarations))
	for key := range declarations {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	state := make(map[string]uint8, len(declarations))
	stack := make([]string, 0, len(declarations))
	ordered := make([]*Declaration, 0, len(declarations))

	var visit func(string) error
	visit = func(key string) error {
		switch state[key] {
		case 2:
			return nil
		case 1:
			return cycleError(stack, key)
		}

		state[key] = 1
		stack = append(stack, key)

		for _, depKey := range collectDeclarationDependencies(declarations[key], declarations, registry) {
			if err := visit(depKey); err != nil {
				return err
			}
		}

		stack = stack[:len(stack)-1]
		state[key] = 2
		ordered = append(ordered, declarations[key])
		return nil
	}

	for _, key := range keys {
		if err := visit(key); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

func collectDeclarationDependencies(
	declaration *Declaration,
	declarations map[string]*Declaration,
	registry *csharp.Registry,
) []string {
	dependencySet := make(map[string]struct{}, len(declaration.BaseTypes))
	for _, base := range declaration.BaseTypes {
		if base.Kind != csharp.TypeNamed || len(base.Arguments) != 0 {
			continue
		}
		baseClass, err := registry.LookupByName(base.Name, declaration.Namespace)
		if err != nil {
			continue
		}
		baseKey := baseClass.QualifiedName()
		if _, ok := declarations[baseKey]; ok {
			dependencySet[baseKey] = struct{}{}
		}
	}
	for _, member := range declaration.Members {
		if member.Default == nil || member.Default.Kind != csharp.LiteralEnum {
			continue
		}
		dependency, err := registry.LookupByName(member.Default.EnumType, declaration.Namespace)
		if err != nil {
			continue
		}
		dependencyKey := dependency.QualifiedName()
		if _, ok := declarations[dependencyKey]; ok {
			dependencySet[dependencyKey] = struct{}{}
		}
	}

	dependencyKeys := make([]string, 0, len(dependencySet))
	for dependencyKey := range dependencySet {
		dependencyKeys = append(dependencyKeys, dependencyKey)
	}
	slices.Sort(dependencyKeys)
	return dependencyKeys
}

func cycleError(stack []string, key string) error {
	cycleStart := max(slices.Index(stack, key), 0)
	cycle := append(slices.Clone(stack[cycleStart:]), key)
	return fmt.Errorf("inheritance cycle: %s", strings.Join(cycle, " -> "))
}

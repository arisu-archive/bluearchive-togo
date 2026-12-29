package golang

import (
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

type emittedCode struct {
	code    string
	imports []string
}

type schemaEmitter struct {
	mapper      *schemaMapper
	packageName string
	structs     structEmitter
}

func newSchemaEmitter(mapper *schemaMapper, packageName string, config Config) *schemaEmitter {
	return &schemaEmitter{
		mapper:      mapper,
		packageName: packageName,
		structs: structEmitter{
			mapper:    mapper,
			omitEmpty: config.OmitEmpty,
			omitZero:  config.OmitZero,
		},
	}
}

func (e *schemaEmitter) emit(declaration *schema.Declaration) (string, error) {
	spec, hasConverter := converterCatalog[declaration.Converter]
	if declaration.Converter != schema.ConverterNone && !hasConverter {
		return "", fmt.Errorf("unsupported converter kind %d", declaration.Converter)
	}

	code, err := e.emitBody(declaration, spec, hasConverter)
	if err != nil {
		return "", err
	}
	if hasConverter && spec.post != nil {
		extra, postErr := spec.post(declaration)
		if postErr != nil {
			return "", postErr
		}
		if extra != nil {
			code.code += extra.code
			code.imports = append(code.imports, extra.imports...)
		}
	}
	if code.code == "" {
		return "", nil
	}
	return assembleGoFile(e.packageName, e.mapper.importAliases, code), nil
}

func (e *schemaEmitter) emitBody(
	declaration *schema.Declaration,
	spec converterSpec,
	hasConverter bool,
) (*emittedCode, error) {
	if hasConverter && spec.emit != nil {
		return spec.emit(declaration)
	}
	switch {
	case declaration.IsEnum:
		return emitIntEnum(declaration)
	case isKeyedCollection(declaration):
		return e.emitKeyedCollection(declaration)
	case isCollection(declaration):
		return e.emitCollection(declaration)
	default:
		return e.structs.emit(declaration)
	}
}

func assembleGoFile(packageName string, aliases map[string]string, code *emittedCode) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "package %s\n\n", packageName)
	if len(code.imports) > 0 {
		seen := make(map[string]bool, len(code.imports))
		for _, path := range code.imports {
			seen[path] = true
		}
		imports := make([]string, 0, len(seen))
		for path := range seen {
			imports = append(imports, path)
		}
		slices.Sort(imports)
		builder.WriteString("import (\n")
		for _, path := range imports {
			if alias := aliases[path]; alias != "" {
				fmt.Fprintf(&builder, "\t%s %q\n", alias, path)
				continue
			}
			fmt.Fprintf(&builder, "\t%q\n", path)
		}
		builder.WriteString(")\n\n")
	}
	builder.WriteString(code.code)
	return builder.String()
}

func isKeyedCollection(declaration *schema.Declaration) bool {
	for _, base := range declaration.BaseTypes {
		if base.Kind == csharp.TypeNamed && base.Name == csTypeKeyedCollection {
			return true
		}
	}
	return false
}

func isCollection(declaration *schema.Declaration) bool {
	for _, base := range declaration.BaseTypes {
		if base.Kind != csharp.TypeNamed {
			continue
		}
		switch base.Name {
		case csTypeCollection, csTypeObservableCollection, csTypeReadOnlyCollection, csTypeReadOnlyObservableCollection:
			return true
		}
	}
	return false
}

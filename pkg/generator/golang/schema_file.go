package golang

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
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

func (e *schemaEmitter) emit(declaration *types.Declaration) (string, error) {
	var (
		code *emittedCode
		err  error
	)
	spec, hasConverter := converterCatalog[declaration.Converter]
	if declaration.Converter != types.ConverterNone && !hasConverter {
		return "", fmt.Errorf("unsupported converter kind %d", declaration.Converter)
	}
	if hasConverter && spec.emit != nil {
		code, err = spec.emit(declaration)
	} else {
		switch {
		case declaration.IsEnum:
			code, err = emitIntEnum(declaration)
		case isKeyedCollection(declaration):
			code, err = e.emitKeyedCollection(declaration)
		case isCollection(declaration):
			code, err = e.emitCollection(declaration)
		default:
			code, err = e.structs.emit(declaration)
		}
	}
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
		sort.Strings(imports)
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

func isKeyedCollection(declaration *types.Declaration) bool {
	for _, base := range declaration.BaseTypes {
		if base.Kind == types.TypeNamed && base.Name == "KeyedCollection" {
			return true
		}
	}
	return false
}

func isCollection(declaration *types.Declaration) bool {
	for _, base := range declaration.BaseTypes {
		if base.Kind != types.TypeNamed {
			continue
		}
		switch base.Name {
		case "Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
			return true
		}
	}
	return false
}

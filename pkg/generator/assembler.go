package generator

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// FileAssembler handles assembly of complete Go files
type FileAssembler struct {
	packageName string
	mapper      *types.Mapper
}

// NewFileAssembler creates a new file assembler
func NewFileAssembler(packageName string, mapper *types.Mapper) *FileAssembler {
	return &FileAssembler{
		packageName: packageName,
		mapper:      mapper,
	}
}

// AssembleFile combines package declaration, imports, and generated code into a complete file
func (a *FileAssembler) AssembleFile(code *GeneratedCode) string {
	var builder strings.Builder

	// 1. Package declaration
	builder.WriteString(fmt.Sprintf("package %s\n\n", a.packageName))

	// 2. Imports (deduplicated and sorted)
	if len(code.Imports) > 0 {
		// Deduplicate imports
		importSet := make(map[string]bool)
		for _, imp := range code.Imports {
			importSet[imp] = true
		}

		// Convert to sorted slice
		imports := make([]string, 0, len(importSet))
		for imp := range importSet {
			imports = append(imports, imp)
		}
		sort.Strings(imports)

		// Write imports section
		builder.WriteString("import (\n")
		for _, imp := range imports {
			// Check if this import has an alias
			if alias := a.mapper.GetAlias(imp); alias != "" {
				builder.WriteString(fmt.Sprintf("\t%s %q\n", alias, imp))
			} else {
				builder.WriteString(fmt.Sprintf("\t%q\n", imp))
			}
		}
		builder.WriteString(")\n\n")
	}

	// 3. Generated code
	builder.WriteString(code.Code)

	return builder.String()
}

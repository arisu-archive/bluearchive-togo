package converter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
	"github.com/arisu-archive/bluearchive-togo/pkg/parser"
	"github.com/arisu-archive/bluearchive-togo/pkg/writer"
	"github.com/sirupsen/logrus"
)

// Converter orchestrates the conversion process
type Converter struct {
	inputPath         string
	outputDir         string
	modulePath        string
	namespaceFilter   string
	namespaceMappings map[string]string // namespace -> import path
	importAliases     map[string]string // import path -> alias
	logger            *logrus.Logger
}

// Option is a functional option for configuring the Converter
type Option func(*Converter)

// WithLogger sets the logger
func WithLogger(logger *logrus.Logger) Option {
	return func(c *Converter) {
		c.logger = logger
	}
}

// WithModulePath sets the Go module path
func WithModulePath(modulePath string) Option {
	return func(c *Converter) {
		c.modulePath = modulePath
	}
}

// WithNamespaceFilter sets the namespace filter
func WithNamespaceFilter(filter string) Option {
	return func(c *Converter) {
		c.namespaceFilter = filter
	}
}

// WithNamespaceMappings sets the namespace mappings
func WithNamespaceMappings(mappings map[string]string) Option {
	return func(c *Converter) {
		c.namespaceMappings = mappings
	}
}

// WithImportAliases sets the import path aliases
func WithImportAliases(aliases map[string]string) Option {
	return func(c *Converter) {
		c.importAliases = aliases
	}
}

// NewConverter creates a new Converter
func NewConverter(inputPath, outputDir string, opts ...Option) *Converter {
	c := &Converter{
		inputPath:         inputPath,
		outputDir:         outputDir,
		namespaceMappings: make(map[string]string),
		importAliases:     make(map[string]string),
		logger:            logrus.New(),
	}

	for _, opt := range opts {
		opt(c)
	}

	return c
}

// Convert executes the conversion process
func (c *Converter) Convert(ctx context.Context) error {
	c.logger.Info("Starting conversion process")

	// Step 1: Validate inputs
	if err := c.validateInputs(); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	// Step 2: Parse C# files
	registry := types.NewRegistry()
	if err := c.parseFiles(ctx, registry); err != nil {
		return fmt.Errorf("parsing failed: %w", err)
	}

	c.logger.Infof("Parsed %d classes", len(registry.GetAllClasses()))

	// Step 3: Filter and resolve classes
	resolver := types.NewResolver(registry, c.namespaceMappings, c.logger)
	classesToConvert, err := resolver.ResolveClasses(c.namespaceFilter)
	if err != nil {
		return fmt.Errorf("class resolution failed: %w", err)
	}

	c.logger.Infof("Selected %d classes for conversion", len(classesToConvert))

	// Step 4: Generate Go code
	if err := c.generateCode(classesToConvert, registry); err != nil {
		return fmt.Errorf("code generation failed: %w", err)
	}

	c.logger.Infof("Successfully converted %d classes to %s", len(classesToConvert), c.outputDir)
	return nil
}

// validateInputs validates converter configuration
func (c *Converter) validateInputs() error {
	// Check input exists
	if _, err := os.Stat(c.inputPath); err != nil {
		return fmt.Errorf("input file/directory does not exist: %s", c.inputPath)
	}

	// Validate namespace mappings format
	for ns, path := range c.namespaceMappings {
		if ns == "" || path == "" {
			return fmt.Errorf("invalid namespace mapping: namespace='%s', path='%s'", ns, path)
		}
	}

	return nil
}

// parseFiles parses all C# files and registers classes
func (c *Converter) parseFiles(ctx context.Context, registry *types.Registry) error {
	p := parser.NewParser()

	// Check if input is file or directory
	info, err := os.Stat(c.inputPath)
	if err != nil {
		return err
	}

	var filesToParse []string

	if info.IsDir() {
		// Parse all .cs files in directory
		err := filepath.Walk(c.inputPath, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if !info.IsDir() && filepath.Ext(path) == ".cs" {
				filesToParse = append(filesToParse, path)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("failed to walk directory: %w", err)
		}
	} else {
		// Single file
		filesToParse = []string{c.inputPath}
	}

	if len(filesToParse) == 0 {
		return fmt.Errorf("no C# files found in input path: %s", c.inputPath)
	}

	c.logger.Infof("Found %d C# files to parse", len(filesToParse))

	// Parse each file
	parsedCount := 0
	for _, filepath := range filesToParse {
		c.logger.Debugf("Parsing file: %s", filepath)

		classes, err := p.ParseFile(ctx, filepath)
		if err != nil {
			c.logger.Warnf("Failed to parse file %s: %v (skipping)", filepath, err)
			continue
		}

		// Register all classes
		for _, class := range classes {
			if err := registry.Register(class); err != nil {
				c.logger.Warnf("Failed to register class %s: %v", class.Name, err)
				continue
			}
		}

		parsedCount++
		c.logger.Debugf("Parsed %d classes from %s", len(classes), filepath)
	}

	if parsedCount == 0 {
		return fmt.Errorf("no files parsed successfully")
	}

	return nil
}

// generateCode generates Go code for all classes
func (c *Converter) generateCode(classes []*types.ClassInfo, registry *types.Registry) error {
	// Create type mapper
	mapper := types.NewMapper(registry, c.namespaceMappings, c.importAliases)

	// Derive package name
	packageName := c.derivePackageName(classes)
	c.logger.Infof("Using package name: %s", packageName)

	// Create generator
	gen := generator.NewGenerator(mapper, packageName)

	// Create writer
	w := writer.NewWriter(c.outputDir)

	// Ensure output directory exists
	if err := w.EnsureOutputDir(); err != nil {
		return err
	}

	// Generate Unity types file (Vector2, Vector3, etc.)
	unityTypesContent := generator.GetUnityTypesFile(packageName)
	if err := w.WriteFile("unity_types.go", unityTypesContent); err != nil {
		return fmt.Errorf("failed to write unity_types.go: %w", err)
	}
	c.logger.Debugf("Generated unity_types.go")

	// Generate code for each class
	for _, class := range classes {
		c.logger.Debugf("Generating code for class: %s", class.Name)

		// Generate file content
		content, err := gen.GenerateFile(class)
		if err != nil {
			return fmt.Errorf("failed to generate code for %s: %w", class.Name, err)
		}

		// Write to file
		filename := class.Name + ".go"
		if err := w.WriteFile(filename, content); err != nil {
			return fmt.Errorf("failed to write file for %s: %w", class.Name, err)
		}

		c.logger.Debugf("Generated file: %s", filename)
	}

	return nil
}

// derivePackageName derives the Go package name
func (c *Converter) derivePackageName(classes []*types.ClassInfo) string {
	// Always use the output directory name as the package name
	return generator.DerivePackageName("", c.outputDir)
}

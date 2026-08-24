package converter

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator/python"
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
	omitEmpty         bool
	omitZero          bool
	targets           []Target
	logger            *logrus.Logger
}

type generationJob struct {
	backend backend.Backend
	classes []*types.ClassInfo
}

// NewConverter creates a new Converter
func NewConverter(inputPath, outputDir string, opts ...Option) *Converter {
	c := &Converter{
		inputPath:         inputPath,
		outputDir:         outputDir,
		namespaceMappings: make(map[string]string),
		importAliases:     make(map[string]string),
		targets:           []Target{TargetGo},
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

	// Step 3: Resolve a target-appropriate class set and configure each backend.
	jobs, err := c.buildGenerationJobs(registry)
	if err != nil {
		return fmt.Errorf("backend setup failed: %w", err)
	}

	// Step 4: Generate every selected backend before writing the validated batch.
	artifacts, err := c.generateArtifacts(registry, jobs)
	if err != nil {
		return fmt.Errorf("code generation failed: %w", err)
	}
	if err := writer.NewWriter(c.outputDir).WriteArtifacts(artifacts); err != nil {
		return fmt.Errorf("artifact writing failed: %w", err)
	}

	c.logger.Infof("Successfully generated %d artifacts for %d targets in %s", len(artifacts), len(jobs), c.outputDir)
	return nil
}

func (c *Converter) buildGenerationJobs(registry *types.Registry) ([]generationJob, error) {
	result := make([]generationJob, 0, len(c.targets))
	for _, target := range c.targets {
		var targetBackend backend.Backend
		var resolutionMappings map[string]string
		switch target {
		case TargetGo:
			packageName := c.derivePackageName()
			c.logger.Infof("Using Go package name: %s", packageName)
			targetBackend = backend.NewGo(backend.GoConfig{
				PackageName:       packageName,
				NamespaceMappings: c.namespaceMappings,
				ImportAliases:     c.importAliases,
				OmitEmpty:         c.omitEmpty,
				OmitZero:          c.omitZero,
			})
			resolutionMappings = c.namespaceMappings
		case TargetPython:
			targetBackend = python.New()
		default:
			return nil, fmt.Errorf("unknown target %q", target)
		}

		resolver := types.NewResolver(registry, resolutionMappings, c.logger)
		classes, err := resolver.ResolveClasses(c.namespaceFilter)
		if err != nil {
			return nil, fmt.Errorf("resolve %s classes: %w", target, err)
		}
		c.logger.Infof("Selected %d classes for %s output", len(classes), target)
		result = append(result, generationJob{backend: targetBackend, classes: classes})
	}
	return result, nil
}

func (c *Converter) generateArtifacts(
	registry *types.Registry,
	jobs []generationJob,
) ([]backend.Artifact, error) {
	multiple := len(jobs) > 1
	var result []backend.Artifact
	for _, job := range jobs {
		generated, err := job.backend.Generate(job.classes, registry)
		if err != nil {
			return nil, fmt.Errorf("generate %s artifacts: %w", job.backend.Name(), err)
		}
		for _, artifact := range generated {
			if multiple {
				artifact.Path = path.Join(job.backend.Name(), artifact.Path)
			}
			result = append(result, artifact)
		}
	}
	return result, nil
}

// validateInputs validates converter configuration
func (c *Converter) validateInputs() error {
	// Check input exists
	if _, err := os.Stat(c.inputPath); err != nil {
		return fmt.Errorf("input file/directory does not exist: %s", c.inputPath)
	}

	if len(c.targets) == 0 {
		return fmt.Errorf("at least one output target is required")
	}
	for _, target := range c.targets {
		if target != TargetGo && target != TargetPython {
			return fmt.Errorf("unknown target %q", target)
		}
		if target == TargetGo && strings.TrimSpace(c.modulePath) == "" {
			return fmt.Errorf("module path is required for Go output")
		}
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

// derivePackageName derives the Go package name
func (c *Converter) derivePackageName() string {
	// Always use the output directory name as the package name
	return generator.DerivePackageName("", c.outputDir)
}

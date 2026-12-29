// Package convert orchestrates C# parsing, dependency resolution, schema
// normalization, target code generation, and validated artifact output.
package convert

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/arisu-archive/bluearchive-togo/internal/artifact"
	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/golang"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
	"github.com/arisu-archive/bluearchive-togo/internal/parser"
	"github.com/arisu-archive/bluearchive-togo/internal/resolve"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

// Converter orchestrates the end-to-end C# to target source conversion pipeline.
type Converter struct {
	inputPath         string
	outputDir         string
	modulePath        string
	namespaceFilter   string
	roots             []string
	namespaceMappings map[string]string // namespace -> import path.
	importAliases     map[string]string // import path -> alias.
	omitEmpty         bool
	omitZero          bool
	targets           []Target
	logger            *logrus.Logger
}

type generationJob struct {
	generator outputGenerator
	schema    *schema.Schema
}

type outputGenerator interface {
	Name() string
	Generate(s *schema.Schema) ([]artifact.Artifact, error)
}

var (
	errNoTargets     = errors.New("at least one output target is required")
	errNoFilesParsed = errors.New("no files parsed successfully")
)

// New creates a new Converter for inputPath and outputDir.
func New(inputPath, outputDir string, opts ...Option) *Converter {
	c := &Converter{
		inputPath:         inputPath,
		outputDir:         outputDir,
		namespaceMappings: make(map[string]string),
		importAliases:     make(map[string]string),
		targets:           []Target{TargetGo},
		logger:            logrus.New(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// Convert executes the conversion pipeline, honoring ctx cancellation before
// parsing, resolution, generation, and artifact writing.
func (c *Converter) Convert(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("conversion canceled: %w", err)
	}
	c.logger.Info("Starting conversion process")

	if err := c.validateInputs(); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	registry := csharp.NewRegistry()
	if err := c.parseFiles(ctx, registry); err != nil {
		return fmt.Errorf("parsing failed: %w", err)
	}
	c.logger.Infof("Parsed %d classes", len(registry.GetAllClasses()))

	jobs, err := c.buildGenerationJobs(ctx, registry)
	if err != nil {
		return fmt.Errorf("generator setup failed: %w", err)
	}

	artifacts, err := c.generateArtifacts(ctx, jobs)
	if err != nil {
		return fmt.Errorf("code generation failed: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("artifact writing canceled: %w", err)
	}
	if err := artifact.NewWriter(c.outputDir).WriteArtifacts(artifacts); err != nil {
		return fmt.Errorf("artifact writing failed: %w", err)
	}

	c.logger.Infof("Successfully generated %d artifacts for %d targets in %s", len(artifacts), len(jobs), c.outputDir)
	return nil
}

func (c *Converter) buildGenerationJobs(ctx context.Context, registry *csharp.Registry) ([]generationJob, error) {
	result := make([]generationJob, 0, len(c.targets))
	for _, target := range c.targets {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("prepare %s target: %w", target, err)
		}
		job, err := c.buildTargetJob(registry, target)
		if err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	return result, nil
}

func (c *Converter) buildTargetJob(registry *csharp.Registry, target Target) (generationJob, error) {
	spec, ok := lookupTarget(target)
	if !ok {
		return generationJob{}, fmt.Errorf("unknown target %q", target)
	}
	targetGenerator := spec.newGenerator(c)

	var resolutionMappings map[string]string
	if spec.resolutionMappings != nil {
		resolutionMappings = spec.resolutionMappings(c)
	}

	var (
		mpIndex      *memorypack.Index
		resolverOpts []resolve.Option
	)
	if spec.memoryPackMode {
		mpIndex = memorypack.NewIndex(registry, resolutionMappings)
		resolverOpts = append(resolverOpts,
			resolve.WithDependencyExpander(resolve.MemoryPackDependencies),
			resolve.WithMemoryPackIndex(mpIndex),
		)
	} else {
		resolverOpts = append(resolverOpts,
			resolve.WithDependencyExpander(schema.ConverterDependencies),
		)
	}

	resolver := resolve.New(registry, resolutionMappings, c.logger, resolverOpts...)
	classes, err := c.resolveTargetClasses(resolver)
	if err != nil {
		return generationJob{}, fmt.Errorf("resolve %s classes: %w", target, err)
	}

	builtSchema, err := c.buildTargetSchema(classes, registry, mpIndex, resolutionMappings)
	if err != nil {
		return generationJob{}, fmt.Errorf("normalize %s schema: %w", target, err)
	}
	c.logger.Infof("Selected %d classes for %s output", len(classes), target)
	return generationJob{generator: targetGenerator, schema: builtSchema}, nil
}

func (c *Converter) resolveTargetClasses(resolver *resolve.Resolver) ([]*csharp.ClassInfo, error) {
	if len(c.roots) > 0 {
		classes, err := resolver.ResolveRoots(c.roots)
		if err != nil {
			return nil, fmt.Errorf("resolve roots: %w", err)
		}
		return classes, nil
	}
	classes, err := resolver.ResolveClasses(c.namespaceFilter)
	if err != nil {
		return nil, fmt.Errorf("resolve namespace %q: %w", c.namespaceFilter, err)
	}
	return classes, nil
}

func (c *Converter) buildTargetSchema(
	classes []*csharp.ClassInfo,
	registry *csharp.Registry,
	mpIndex *memorypack.Index,
	resolutionMappings map[string]string,
) (*schema.Schema, error) {
	if mpIndex != nil {
		built, err := schema.Build(
			classes,
			registry,
			schema.WithMemoryPackIndex(mpIndex),
			schema.WithRoots(c.roots),
			schema.WithNamespaceMappings(resolutionMappings),
		)
		if err != nil {
			return nil, fmt.Errorf("build MemoryPack schema: %w", err)
		}
		return built, nil
	}
	built, err := schema.Build(classes, registry)
	if err != nil {
		return nil, fmt.Errorf("build JSON schema: %w", err)
	}
	return built, nil
}

func (*Converter) generateArtifacts(ctx context.Context, jobs []generationJob) ([]artifact.Artifact, error) {
	multiple := len(jobs) > 1
	var result []artifact.Artifact
	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("generate %s artifacts: %w", job.generator.Name(), err)
		}
		generated, err := job.generator.Generate(job.schema)
		if err != nil {
			return nil, fmt.Errorf("generate %s artifacts: %w", job.generator.Name(), err)
		}
		for _, item := range generated {
			if multiple {
				item.Path = path.Join(job.generator.Name(), item.Path)
			}
			result = append(result, item)
		}
	}
	return result, nil
}

func (c *Converter) validateInputs() error {
	if _, err := os.Stat(c.inputPath); err != nil {
		return fmt.Errorf("input file/directory does not exist: %s", c.inputPath)
	}
	if len(c.targets) == 0 {
		return errNoTargets
	}
	for _, target := range c.targets {
		spec, ok := lookupTarget(target)
		if !ok {
			return fmt.Errorf("unknown target %q", target)
		}
		if spec.requiresModulePath && strings.TrimSpace(c.modulePath) == "" {
			return fmt.Errorf("module path is required for %s output", target)
		}
	}
	for ns, importPath := range c.namespaceMappings {
		if ns == "" || importPath == "" {
			return fmt.Errorf("invalid namespace mapping: namespace='%s', path='%s'", ns, importPath)
		}
	}
	return nil
}

func (c *Converter) parseFiles(ctx context.Context, registry *csharp.Registry) error {
	filesToParse, err := c.collectInputFiles(ctx)
	if err != nil {
		return err
	}
	c.logger.Infof("Found %d C# files to parse", len(filesToParse))

	p := parser.NewParser()
	parsedCount := 0
	for _, filePath := range filesToParse {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("parse files: %w", err)
		}
		c.logger.Debugf("Parsing file: %s", filePath)

		classes, err := p.ParseFile(ctx, filePath)
		if err != nil {
			if isContextError(ctx, err) {
				return fmt.Errorf("parse %s: %w", filePath, err)
			}
			c.logger.Warnf("Failed to parse file %s: %v (skipping)", filePath, err)
			continue
		}

		for _, class := range classes {
			if err := registry.Register(class); err != nil {
				c.logger.Warnf("Failed to register class %s: %v", class.Name, err)
				continue
			}
		}

		parsedCount++
		c.logger.Debugf("Parsed %d classes from %s", len(classes), filePath)
	}

	if parsedCount == 0 {
		return errNoFilesParsed
	}
	return nil
}

func (c *Converter) collectInputFiles(ctx context.Context) ([]string, error) {
	info, err := os.Stat(c.inputPath)
	if err != nil {
		return nil, fmt.Errorf("stat input path %s: %w", c.inputPath, err)
	}
	if !info.IsDir() {
		return []string{c.inputPath}, nil
	}

	var filesToParse []string
	walkErr := filepath.WalkDir(c.inputPath, func(entryPath string, entry fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("walk directory canceled: %w", ctxErr)
		}
		if err != nil {
			return err
		}
		if !entry.IsDir() && filepath.Ext(entryPath) == ".cs" {
			filesToParse = append(filesToParse, entryPath)
		}
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("failed to walk directory: %w", walkErr)
	}
	if len(filesToParse) == 0 {
		return nil, fmt.Errorf("no C# files found in input path: %s", c.inputPath)
	}
	return filesToParse, nil
}

func isContextError(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func (c *Converter) derivePackageName() string {
	return golang.DerivePackageName("", c.outputDir)
}

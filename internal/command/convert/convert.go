package convert

import (
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/command"
	"github.com/arisu-archive/bluearchive-togo/pkg/converter"
	"github.com/spf13/cobra"
)

type convertCmd struct {
	input             string
	output            string
	modulePath        string
	namespace         string
	namespaceMappings []string // Format: "Namespace=import/path"
	targets           []string
	omitEmpty         bool
	omitZero          bool
}

func NewConvertCmd() *cobra.Command {
	c := &convertCmd{}
	cmd := &cobra.Command{
		Use:   "convert",
		Short: "Convert decompiled C# models into Go and Python source code.",
		Long:  `Convert decompiled C# models into Go and Python source code using tree-sitter.`,
		RunE:  command.RunE("convert", c.execute),
	}

	cmd.Flags().StringVarP(&c.input, "input", "i", "", "Input C# file to convert (required)")
	if err := cmd.MarkFlagRequired("input"); err != nil {
		panic(fmt.Errorf("failed to mark input flag as required: %w", err))
	}
	cmd.Flags().StringVarP(&c.output, "output", "o", "", "Output directory (required)")
	if err := cmd.MarkFlagRequired("output"); err != nil {
		panic(fmt.Errorf("failed to mark output flag as required: %w", err))
	}
	cmd.Flags().StringVarP(&c.namespace, "namespace", "n", "", "Target C# namespace to convert (required)")
	if err := cmd.MarkFlagRequired("namespace"); err != nil {
		panic(fmt.Errorf("failed to mark namespace flag as required: %w", err))
	}
	cmd.Flags().StringVarP(&c.modulePath, "module", "m", "", "Go module base path (required when target go is selected)")
	targetHelp := fmt.Sprintf("Output target: %s (optional, repeatable; default go)", strings.Join(converter.SupportedTargetNames(), " or "))
	cmd.Flags().StringSliceVar(&c.targets, "target", nil, targetHelp)
	cmd.Flags().BoolVar(&c.omitEmpty, "omit-empty", false, "Add omitempty tags to all struct fields")
	cmd.Flags().BoolVar(&c.omitZero, "omit-zero", false, "Add omitzero tags to all struct fields")
	cmd.Flags().StringSliceVar(&c.namespaceMappings, "map", nil, "Namespace mappings in format 'Namespace=importPath' or 'Namespace=alias:importPath' (optional, can be repeated)")
	return cmd
}

func (c *convertCmd) execute(cmd *cobra.Command, args []string) error {
	targets, err := c.validate()
	if err != nil {
		return err
	}

	logger := command.GetLogger(cmd.Context())
	logger.Infof("Starting conversion: input=%s, output=%s, module=%s, namespace=%s",
		c.input, c.output, c.modulePath, c.namespace)

	// Parse namespace mappings (format: Namespace=importPath or Namespace=alias:importPath)
	mappings := make(map[string]string)
	aliases := make(map[string]string) // importPath -> alias
	for _, mapping := range c.namespaceMappings {
		parts := strings.SplitN(mapping, "=", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid namespace mapping format '%s', expected 'Namespace=importPath' or 'Namespace=alias:importPath'", mapping)
		}
		namespace := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		// Check if value contains alias (format: alias:importPath)
		var importPath, alias string
		if strings.Contains(value, ":") {
			aliasParts := strings.SplitN(value, ":", 2)
			alias = strings.TrimSpace(aliasParts[0])
			importPath = strings.TrimSpace(aliasParts[1])
			aliases[importPath] = alias
			logger.Debugf("Namespace mapping: %s -> %s (alias: %s)", namespace, importPath, alias)
		} else {
			importPath = value
			logger.Debugf("Namespace mapping: %s -> %s", namespace, importPath)
		}

		mappings[namespace] = importPath
	}

	// Create and run converter
	conv := converter.NewConverter(c.input, c.output,
		converter.WithLogger(logger),
		converter.WithModulePath(c.modulePath),
		converter.WithNamespaceFilter(c.namespace),
		converter.WithNamespaceMappings(mappings),
		converter.WithImportAliases(aliases),
		converter.WithOmitEmpty(c.omitEmpty),
		converter.WithOmitZero(c.omitZero),
		converter.WithTargets(targets...))
	if err := conv.Convert(cmd.Context()); err != nil {
		return fmt.Errorf("conversion failed: %w", err)
	}

	return nil
}

func (c *convertCmd) validate() ([]converter.Target, error) {
	targets, err := converter.ParseTargets(c.targets)
	if err != nil {
		return nil, err
	}
	for _, target := range targets {
		if converter.TargetRequiresModulePath(target) && strings.TrimSpace(c.modulePath) == "" {
			return nil, fmt.Errorf("--module is required when target %s is selected", target)
		}
	}
	return targets, nil
}

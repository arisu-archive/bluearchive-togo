package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/arisu-archive/bluearchive-togo/internal/convert"
)

type convertOptions struct {
	input             string
	output            string
	modulePath        string
	namespace         string
	roots             []string
	namespaceMappings []string
	targets           []string
	omitEmpty         bool
	omitZero          bool
}

type parsedMappings struct {
	namespaces map[string]string
	aliases    map[string]string
}

var (
	errNamespaceOrRootsRequired = errors.New("--namespace is required when --roots is not set")
	errEmptyRootType            = errors.New("invalid empty root type in --roots")
)

func newConvertCommand() *cobra.Command {
	opts := &convertOptions{}
	cmd := &cobra.Command{
		Use:   "convert",
		Short: "Convert decompiled C# models into Go and Python source code.",
		Long:  `Convert decompiled C# models into Go and Python source code using tree-sitter.`,
		RunE:  RunE("convert", opts.execute),
	}

	cmd.Flags().StringVarP(&opts.input, "input", "i", "", "Input C# file to convert (required)")
	if err := cmd.MarkFlagRequired("input"); err != nil {
		panic(fmt.Errorf("failed to mark input flag as required: %w", err))
	}
	cmd.Flags().StringVarP(&opts.output, "output", "o", "", "Output directory (required)")
	if err := cmd.MarkFlagRequired("output"); err != nil {
		panic(fmt.Errorf("failed to mark output flag as required: %w", err))
	}
	cmd.Flags().StringVarP(&opts.namespace, "namespace", "n", "", "Target C# namespace to convert (required unless --roots is set)")
	cmd.Flags().StringSliceVar(&opts.roots, "roots", nil, "Root fully-qualified C# type names for transitive resolution (comma-separated or repeatable; makes --namespace optional)")
	cmd.Flags().StringVarP(&opts.modulePath, "module", "m", "", "Go module base path (required when target go or go-memorypack is selected)")
	targetHelp := fmt.Sprintf("Output target: %s (optional, repeatable; default go)", strings.Join(convert.SupportedTargetNames(), ", "))
	cmd.Flags().StringSliceVar(&opts.targets, "target", nil, targetHelp)
	cmd.Flags().BoolVar(&opts.omitEmpty, "omit-empty", false, "Add omitempty tags to all struct fields")
	cmd.Flags().BoolVar(&opts.omitZero, "omit-zero", false, "Add omitzero tags to all struct fields")
	cmd.Flags().StringSliceVar(&opts.namespaceMappings, "map", nil, "Namespace mappings in format 'Namespace=importPath' or 'Namespace=alias:importPath' (optional, can be repeated)")
	return cmd
}

func (opts *convertOptions) execute(cmd *cobra.Command, _ []string) error {
	targets, roots, err := opts.validate()
	if err != nil {
		return err
	}

	logger := GetLogger(cmd.Context())
	logger.Infof("Starting conversion: input=%s, output=%s, module=%s, namespace=%s, roots=%v",
		opts.input, opts.output, opts.modulePath, opts.namespace, roots)

	parsed, err := parseNamespaceMappings(opts.namespaceMappings, logger)
	if err != nil {
		return err
	}

	conv := convert.New(opts.input, opts.output,
		convert.WithLogger(logger),
		convert.WithModulePath(opts.modulePath),
		convert.WithNamespaceFilter(opts.namespace),
		convert.WithRoots(roots...),
		convert.WithNamespaceMappings(parsed.namespaces),
		convert.WithImportAliases(parsed.aliases),
		convert.WithOmitEmpty(opts.omitEmpty),
		convert.WithOmitZero(opts.omitZero),
		convert.WithTargets(targets...),
	)
	if err := conv.Convert(cmd.Context()); err != nil {
		return fmt.Errorf("conversion failed: %w", err)
	}
	return nil
}

func (opts *convertOptions) validate() ([]convert.Target, []string, error) {
	targets, err := convert.ParseTargets(opts.targets)
	if err != nil {
		return nil, nil, fmt.Errorf("parse --target: %w", err)
	}
	roots, err := parseRoots(opts.roots)
	if err != nil {
		return nil, nil, err
	}
	if len(roots) == 0 && strings.TrimSpace(opts.namespace) == "" {
		return nil, nil, errNamespaceOrRootsRequired
	}
	for _, target := range targets {
		if convert.TargetRequiresModulePath(target) && strings.TrimSpace(opts.modulePath) == "" {
			return nil, nil, fmt.Errorf("--module is required when target %s is selected", target)
		}
	}
	return targets, roots, nil
}

func parseNamespaceMappings(
	rawMappings []string,
	logger *logrus.Logger,
) (parsedMappings, error) {
	mappings := make(map[string]string, len(rawMappings))
	aliases := make(map[string]string)
	for _, mapping := range rawMappings {
		namespace, value, ok := strings.Cut(mapping, "=")
		if !ok {
			return parsedMappings{}, fmt.Errorf("invalid namespace mapping format '%s', expected 'Namespace=importPath' or 'Namespace=alias:importPath'", mapping)
		}
		namespace = strings.TrimSpace(namespace)
		value = strings.TrimSpace(value)

		if alias, importPath, hasAlias := strings.Cut(value, ":"); hasAlias {
			alias = strings.TrimSpace(alias)
			importPath = strings.TrimSpace(importPath)
			aliases[importPath] = alias
			mappings[namespace] = importPath
			logger.Debugf("Namespace mapping: %s -> %s (alias: %s)", namespace, importPath, alias)
			continue
		}
		mappings[namespace] = value
		logger.Debugf("Namespace mapping: %s -> %s", namespace, value)
	}
	return parsedMappings{namespaces: mappings, aliases: aliases}, nil
}

func parseRoots(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool)
	result := make([]string, 0, len(values))
	for _, value := range values {
		for raw := range strings.SplitSeq(value, ",") {
			root := strings.TrimSpace(raw)
			if root == "" {
				return nil, errEmptyRootType
			}
			if !seen[root] {
				seen[root] = true
				result = append(result, root)
			}
		}
	}
	return result, nil
}

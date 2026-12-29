// Package cli implements the Cobra command tree, structured logging setup,
// and panic-guarded command execution for ba-togo.
package cli

import (
	"context"
	"io"

	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

// IOStreams binds standard input, output, and error streams for CLI execution.
type IOStreams struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

type rootState struct {
	verbose    bool
	jsonFormat bool
	logger     *logrus.Logger
}

// NewRootCommand constructs a fresh Cobra command tree for ba-togo.
func NewRootCommand(version string) *cobra.Command {
	state := &rootState{}
	return buildRootCommand(version, state)
}

// Execute runs the ba-togo CLI with the supplied context, version, streams, and
// arguments, returning process exit code 0 on success or 1 on failure.
func Execute(ctx context.Context, version string, streams IOStreams, args []string) int {
	state := &rootState{}
	cmd := buildRootCommand(version, state)
	cmd.SetIn(streams.In)
	cmd.SetOut(streams.Out)
	cmd.SetErr(streams.Err)
	cmd.SetArgs(args)

	if err := cmd.ExecuteContext(ctx); err != nil {
		logger := state.logger
		if logger == nil {
			logger = NewLogger(cmd.ErrOrStderr(), state.verbose, state.jsonFormat)
		}
		logger.WithContext(ctx).WithError(err).Error("ba-togo failed.")
		return 1
	}
	return 0
}

func buildRootCommand(version string, state *rootState) *cobra.Command {
	cmd := &cobra.Command{
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
		Use:               "ba-togo <command> [flags]",
		Short:             "Convert decompiled C# models into Go and Python source code.",
		Long:              `Blue Archive To Go uses tree-sitter to convert decompiled C# models into Go and Python source code.`,
		Example:           "ba-togo convert --input <input file/directory> --output <output directory> --namespace <namespace>",
		Version:           version,
		SilenceErrors:     true,
		SilenceUsage:      true,
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			logger := NewLogger(cmd.ErrOrStderr(), state.verbose, state.jsonFormat)
			if state.verbose {
				logger.Debug("verbose mode enabled")
			}
			if state.jsonFormat {
				logger.Debug("json log format enabled")
			}
			state.logger = logger
			cmd.SetContext(WithLogger(cmd.Context(), logger))
		},
		PersistentPostRun: func(cmd *cobra.Command, _ []string) {
			logger := GetLogger(cmd.Context())
			logger.WithContext(cmd.Context()).Info("ba-togo completed successfully")
		},
	}

	cmd.PersistentFlags().BoolVarP(&state.verbose, "verbose", "v", false, "Enable verbose mode")
	cmd.PersistentFlags().BoolVarP(&state.jsonFormat, "json", "j", false, "Enable JSON log format")
	cmd.AddCommand(newConvertCommand())
	return cmd
}

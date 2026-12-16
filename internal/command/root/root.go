package root

import (
	"io"

	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/arisu-archive/bluearchive-togo/internal/command"
	"github.com/arisu-archive/bluearchive-togo/internal/command/convert"
)

type rootCmd struct {
	cmd        *cobra.Command
	exit       func(int)
	verbose    bool
	jsonFormat bool
}

func Execute(version string, exit func(int), in io.Reader, out, err io.Writer, args []string) {
	newRootCmd(version, exit, in, out, err).Execute(args)
}

func (r *rootCmd) Execute(args []string) {
	r.cmd.SetArgs(args)
	if err := r.cmd.Execute(); err != nil {
		logger := command.GetLogger(r.cmd.Context())
		// If logger wasn't set up, configure it to use command's error output
		if logger == logrus.StandardLogger() {
			logger.SetOutput(r.cmd.ErrOrStderr())
		}
		logger.WithContext(r.cmd.Context()).WithError(err).Error("ba-togo failed.")
		r.exit(1)
	}
}

func newRootCmd(version string, exit func(int), in io.Reader, out, err io.Writer) *rootCmd {
	root := &rootCmd{
		exit: exit,
	}

	cmd := &cobra.Command{
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
		Use:               "todo <command> [flags]",
		Short:             "Convert decompiled C# models into Go and Python source code.",
		Long:              `Blue Archive To Go uses tree-sitter to convert decompiled C# models into Go and Python source code.`,
		Example:           "ba-togo convert --input <input file/directory> --output <output directory> --namespace <namespace>",
		Version:           version,
		SilenceErrors:     false,
		SilenceUsage:      false,
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			logger := logrus.New()
			logger.SetLevel(logrus.InfoLevel)
			if root.verbose {
				logger.SetLevel(logrus.DebugLevel)
				logger.Debug("verbose mode enabled")
			}
			if root.jsonFormat {
				logger.SetFormatter(&logrus.JSONFormatter{})
				logger.Debug("json log format enabled")
			}

			cmd.SetContext(command.WithLogger(cmd.Context(), logger))
		},
		PersistentPostRun: func(cmd *cobra.Command, args []string) {
			logger := command.GetLogger(cmd.Context())
			logger.WithContext(cmd.Context()).Info("ba-togo completed successfully")
		},
	}
	cmd.PersistentFlags().BoolVarP(&root.verbose, "verbose", "v", false, "Enable verbose mode")
	cmd.PersistentFlags().BoolVarP(&root.jsonFormat, "json", "j", false, "Enable JSON log format")

	cmd.AddCommand(convert.NewConvertCmd())
	cmd.SetIn(in)
	cmd.SetOut(out)
	cmd.SetErr(err)

	root.cmd = cmd
	return root
}

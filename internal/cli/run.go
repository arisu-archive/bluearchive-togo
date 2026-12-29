package cli

import (
	"fmt"
	"runtime"
	"time"

	"github.com/spf13/cobra"
)

// CommandExecutor is the Cobra RunE handler signature.
type CommandExecutor func(cmd *cobra.Command, args []string) error

// RunE wraps a Cobra command handler with panic recovery, timing, and
// structured completion logging.
func RunE(verb string, fn func(cmd *cobra.Command, args []string) error) CommandExecutor {
	return func(cmd *cobra.Command, args []string) error {
		start := time.Now()
		var (
			runErr   error
			panicked any
		)
		func() {
			defer func() {
				if r := recover(); r != nil {
					buf := make([]byte, 1024*1024)
					n := runtime.Stack(buf, false)
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "panic: %v\n%s\n", r, buf[:n])
					panicked = r
				}
			}()
			runErr = fn(cmd, args)
		}()

		if panicked != nil {
			return fmt.Errorf("%s failed after %s: %v", verb, time.Since(start).Truncate(time.Second), panicked)
		}
		if runErr != nil {
			return fmt.Errorf("%s failed after %s: %w", verb, time.Since(start).Truncate(time.Second), runErr)
		}

		logger := GetLogger(cmd.Context())
		logger.WithField("duration", time.Since(start).Truncate(time.Millisecond)).Info(verb + " completed")
		return nil
	}
}

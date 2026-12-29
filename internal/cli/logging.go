package cli

import (
	"context"
	"io"

	"github.com/sirupsen/logrus"
)

type loggerContextKey struct{}

// NewLogger constructs a logrus logger writing to out with the requested
// verbosity and output format.
func NewLogger(out io.Writer, verbose, jsonFormat bool) *logrus.Logger {
	logger := logrus.New()
	if out != nil {
		logger.SetOutput(out)
	}
	logger.SetLevel(logrus.InfoLevel)
	if verbose {
		logger.SetLevel(logrus.DebugLevel)
	}
	if jsonFormat {
		logger.SetFormatter(&logrus.JSONFormatter{})
	}
	return logger
}

// WithLogger attaches logger to ctx.
func WithLogger(ctx context.Context, logger *logrus.Logger) context.Context {
	return context.WithValue(ctx, loggerContextKey{}, logger)
}

// GetLogger returns the logger stored in ctx or a default stderr logger if absent.
func GetLogger(ctx context.Context) *logrus.Logger {
	if ctx != nil {
		if logger, ok := ctx.Value(loggerContextKey{}).(*logrus.Logger); ok && logger != nil {
			return logger
		}
	}
	return logrus.New()
}

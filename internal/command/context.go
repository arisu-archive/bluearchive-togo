package command

import (
	"context"

	"github.com/sirupsen/logrus"
)

type loggerContextKey struct{}

func WithLogger(ctx context.Context, logger *logrus.Logger) context.Context {
	return context.WithValue(ctx, loggerContextKey{}, logger)
}

func GetLogger(ctx context.Context) *logrus.Logger {
	logger, ok := ctx.Value(loggerContextKey{}).(*logrus.Logger)
	if !ok || logger == nil {
		return logrus.StandardLogger()
	}
	return logger
}

package main

import (
	"fmt"
	"io"
	"log"
)

type logLevel int

const (
	levelDebug logLevel = iota
	levelInfo
	levelWarning
	levelError
)

type appLogger struct {
	base  *log.Logger
	level logLevel
}

func newLogger(output io.Writer, level logLevel) *appLogger {
	return &appLogger{base: log.New(output, "", 0), level: level}
}

func parseLogLevel(value string) (logLevel, error) {
	switch value {
	case "debug":
		return levelDebug, nil
	case "info":
		return levelInfo, nil
	case "warning":
		return levelWarning, nil
	case "error":
		return levelError, nil
	default:
		return 0, fmt.Errorf("invalid log level %q", value)
	}
}

func (logger *appLogger) logf(level logLevel, label, format string, arguments ...any) {
	if level >= logger.level {
		logger.base.Printf(label+": "+format, arguments...)
	}
}

func (logger *appLogger) Debugf(format string, arguments ...any) {
	logger.logf(levelDebug, "DEBUG", format, arguments...)
}

func (logger *appLogger) Infof(format string, arguments ...any) {
	logger.logf(levelInfo, "INFO", format, arguments...)
}

func (logger *appLogger) Warningf(format string, arguments ...any) {
	logger.logf(levelWarning, "WARNING", format, arguments...)
}

func (logger *appLogger) Errorf(format string, arguments ...any) {
	logger.logf(levelError, "ERROR", format, arguments...)
}

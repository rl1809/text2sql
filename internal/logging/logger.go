// Package logging provides structured logging for the text2sql pipeline.
// It wraps the standard library slog API with a phuslu/log backend for
// maximum throughput with zero allocations on the hot path.
//
// Usage:
//
//	log := logging.New(logging.LevelInfo, logging.WithOutput(os.Stderr))
//	log.Info("pipeline started", "question", question)
//
// The Logger is safe for concurrent use.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/phuslu/log"
)

// Level maps to slog levels.
type Level = slog.Level

const (
	LevelDebug = slog.LevelDebug
	LevelInfo  = slog.LevelInfo
	LevelWarn  = slog.LevelWarn
	LevelError = slog.LevelError
)

// Option configures a Logger.
type Option func(*Logger)

// WithOutput sets the output destination (default: os.Stderr).
func WithOutput(w io.Writer) Option {
	return func(l *Logger) { l.handler = newHandler(w, l.level) }
}

// WithLevel sets the minimum log level (default: LevelInfo).
func WithLevel(lvl Level) Option {
	return func(l *Logger) { l.handler = newHandler(l.w, lvl) }
}

func newHandler(w io.Writer, lvl Level) slog.Handler {
	opts := &slog.HandlerOptions{Level: lvl}
	return log.SlogNewJSONHandler(w, opts)
}

// Logger is a structured logger backed by phuslu/log.
// It exposes a slim wrapper API on top of the underlying slog.Handler, routing
// zero-allocation hot paths through the phuslu/log engine.
type Logger struct {
	w       io.Writer
	level   Level
	handler slog.Handler
}

// New creates a new structured logger writing to w at the given level.
func New(level Level, opts ...Option) *Logger {
	l := &Logger{w: os.Stderr, level: level}
	for _, opt := range opts {
		opt(l)
	}
	l.handler = newHandler(l.w, l.level)
	return l
}

// NewDefault returns a LevelInfo logger writing to os.Stderr.
func NewDefault() *Logger { return New(LevelInfo) }

// Logger returns the underlying *slog.Logger for full slog API access.
func (l *Logger) Logger() *slog.Logger {
	return slog.New(l.handler)
}

// Enabled reports whether the given level is enabled.
func (l *Logger) Enabled(level Level) bool {
	return l.handler.Enabled(nil, level)
}

// Debug logs at LevelDebug.
func (l *Logger) Debug(msg string, args ...any) {
	slog.New(l.handler).Debug(msg, args...)
}

// Info logs at LevelInfo.
func (l *Logger) Info(msg string, args ...any) {
	slog.New(l.handler).Info(msg, args...)
}

// Warn logs at LevelWarn.
func (l *Logger) Warn(msg string, args ...any) {
	slog.New(l.handler).Warn(msg, args...)
}

// Error logs at LevelError.
func (l *Logger) Error(msg string, args ...any) {
	slog.New(l.handler).Error(msg, args...)
}

// With returns a Logger with the given attributes added to the handler.
func (l *Logger) With(args ...any) *Logger {
	return &Logger{w: l.w, level: l.level, handler: l.handler.WithAttrs(toAttrs(args))}
}

func toAttrs(args []any) []slog.Attr {
	attrs := make([]slog.Attr, 0, len(args)/2)
	for i := 0; i+1 < len(args); i += 2 {
		key := fmt.Sprintf("%v", args[i])
		attrs = append(attrs, slog.Any(key, args[i+1]))
	}
	return attrs
}

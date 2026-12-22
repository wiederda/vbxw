//go:build !windows && !linux && !darwin

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
)

// IsService wird auf nicht unterstützten Plattformen nicht verwendet.
func IsService() bool { return false }

// Run führt den Server im Vordergrund aus.
func Run(opts RunOptions) error { return opts.Run(context.Background()) }

// Install wird auf dieser Plattform nicht unterstützt.
func Install(InstallOptions) error { return unsupported() }

// Uninstall wird auf dieser Plattform nicht unterstützt.
func Uninstall() error { return unsupported() }

// Start wird auf dieser Plattform nicht unterstützt.
func Start() error { return unsupported() }

// Stop wird auf dieser Plattform nicht unterstützt.
func Stop() error { return unsupported() }

// Status wird auf dieser Plattform nicht unterstützt.
func Status() (string, error) { return "", unsupported() }

// Logger schreibt auf die Standardfehlerausgabe.
func Logger(level slog.Level) (*slog.Logger, io.Closer, error) {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})), nopCloser{}, nil
}

func unsupported() error {
	return fmt.Errorf("Dienstverwaltung wird auf %s nicht unterstützt", runtime.GOOS)
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

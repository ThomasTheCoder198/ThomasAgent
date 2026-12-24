// Package genfile formats and writes the files the contract generators produce.
package genfile

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"
)

const (
	dirPerm = 0o755
	// FilePerm is the mode of every generated file.
	FilePerm = 0o644
)

// WriteAll writes each content to its path, creating directories. An empty path means that output was not asked for.
func WriteAll(outputs map[string]string) error {
	for path, content := range outputs {
		if path == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
			return fmt.Errorf("mkdir for %s: %w", path, err)
		}
		if err := os.WriteFile(path, []byte(content), FilePerm); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	return nil
}

// FormatGo gofmts generated Go source.
func FormatGo(source string) (string, error) {
	formatted, err := format.Source([]byte(source))
	if err != nil {
		return "", fmt.Errorf("gofmt generated code: %w", err)
	}
	return string(formatted), nil
}

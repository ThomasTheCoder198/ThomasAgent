package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/thomasthecoder198/thomastheragx/contracts/internal/permissiongen"
)

const (
	dirPerm  = 0o755
	filePerm = 0o644
)

func main() {
	inputPath := flag.String("in", "permissions.json", "permission catalog file")
	goOut := flag.String("go", "", "Go output file")
	tsOut := flag.String("ts", "", "TypeScript output file")
	flag.Parse()

	if err := run(*inputPath, *goOut, *tsOut); err != nil {
		fmt.Fprintln(os.Stderr, "permissiongen:", err)
		os.Exit(1)
	}
}

func run(inputPath, goOut, tsOut string) error {
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", inputPath, err)
	}
	catalog, err := permissiongen.Parse(raw)
	if err != nil {
		return err
	}
	goSrc, err := permissiongen.RenderGo(catalog)
	if err != nil {
		return err
	}
	outputs := map[string]string{goOut: goSrc, tsOut: permissiongen.RenderTS(catalog)}
	for path, content := range outputs {
		if path == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
			return fmt.Errorf("mkdir for %s: %w", path, err)
		}
		if err := os.WriteFile(path, []byte(content), filePerm); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	return nil
}

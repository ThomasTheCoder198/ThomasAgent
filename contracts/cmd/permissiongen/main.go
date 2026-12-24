package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/thomasthecoder198/thomastheragx/contracts/internal/genfile"
	"github.com/thomasthecoder198/thomastheragx/contracts/internal/permissiongen"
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
	return genfile.WriteAll(outputs)
}

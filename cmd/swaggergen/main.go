package main

import (
	"bytes"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	if err := generate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate() error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			return fmt.Errorf("go.mod not found")
		}
		root = parent
	}
	command := exec.Command("go", "run", "github.com/swaggo/swag/cmd/swag@v1.16.6", "init", "-g", "main.go", "-d", "./cmd/deposit_month,./internal/app/handler,./internal/app/dto", "--parseInternal", "-o", "docs")
	command.Dir = root
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return err
	}
	path := filepath.Join(root, "docs", "docs.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return err
	}
	var output bytes.Buffer
	if err := format.Node(&output, fset, file); err != nil {
		return err
	}
	return os.WriteFile(path, output.Bytes(), 0644)
}

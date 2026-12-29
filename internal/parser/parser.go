// Package parser extracts C# type metadata from source files using tree-sitter.
// It is the sole package in this repository that uses CGO.
package parser

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"

	sitter "github.com/smacker/go-tree-sitter"
	tscsharp "github.com/smacker/go-tree-sitter/csharp"
)

// Parser parses C# source files into csharp.ClassInfo values using tree-sitter.
type Parser struct {
	parser *sitter.Parser
}

// NewParser creates a new C# parser backed by tree-sitter-c-sharp.
func NewParser() *Parser {
	p := sitter.NewParser()
	p.SetLanguage(tscsharp.GetLanguage())
	return &Parser{parser: p}
}

// ParseFile reads and parses a C# source file, returning all discovered types.
func (p *Parser) ParseFile(ctx context.Context, filePath string) ([]*csharp.ClassInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", filePath, err)
	}
	content, err := readSourceFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", filePath, err)
	}
	classes, err := p.ParseSource(ctx, content)
	if err != nil {
		return nil, fmt.Errorf("failed to parse file %s: %w", filePath, err)
	}
	return classes, nil
}

// ParseSource parses raw C# source bytes and extracts all discovered types.
func (p *Parser) ParseSource(ctx context.Context, content []byte) ([]*csharp.ClassInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("parse C# source: %w", err)
	}
	tree, err := p.parser.ParseCtx(ctx, nil, content)
	if err != nil {
		return nil, fmt.Errorf("parse C# source: %w", err)
	}
	defer tree.Close()

	extractor := &fileExtractor{
		source:  content,
		classes: make([]*csharp.ClassInfo, 0),
	}
	extractor.walk(tree.RootNode(), walkScope{})
	return extractor.classes, nil
}

func readSourceFile(filePath string) ([]byte, error) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, fmt.Errorf("resolve path %s: %w", filePath, err)
	}
	realPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return nil, fmt.Errorf("resolve symlinks for %s: %w", filePath, err)
	}
	root, err := os.OpenRoot(filepath.Dir(realPath))
	if err != nil {
		return nil, fmt.Errorf("open directory for %s: %w", filePath, err)
	}
	defer root.Close()

	file, err := root.Open(filepath.Base(realPath))
	if err != nil {
		return nil, fmt.Errorf("open file %s: %w", filePath, err)
	}
	defer file.Close()

	content, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read content of %s: %w", filePath, err)
	}
	return content, nil
}

package run

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestRunConsumersNeverResolveContentThroughStorageRootBlobTree(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source path unavailable")
	}
	internal := filepath.Dir(filepath.Dir(here))
	for _, name := range []string{"run", "archive", "cli", "report"} {
		files, err := os.ReadDir(filepath.Join(internal, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if !strings.HasSuffix(file.Name(), ".go") || strings.HasSuffix(file.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(internal, name, file.Name())
			node, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(node, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || selector.Sel.Name != "Join" {
					return true
				}
				pkg, ok := selector.X.(*ast.Ident)
				if !ok || pkg.Name != "filepath" {
					return true
				}
				for i, arg := range call.Args {
					literal, ok := arg.(*ast.BasicLit)
					if !ok {
						continue
					}
					part, err := strconv.Unquote(literal.Value)
					if err != nil || part != "blobs" {
						continue
					}
					first, ok := call.Args[0].(*ast.Ident)
					if i == 0 || !ok || first.Name != "runDir" {
						t.Errorf("%s: content path does not start at the owning run directory", path)
					}
				}
				return true
			})
		}
	}
}

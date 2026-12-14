package run

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

// Guard the attempt-to-log boundary: the provider's designated Review bytes
// have one canonical parse; accepted parse facts are retained, not recomputed.
// Restoring a logged operator supply may decode its structured value but may
// not call either the Review parser or the stage response parser again.
func TestReviewAttemptAndAcceptedRecoveryParseOnceInventory(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source location unavailable")
	}
	for _, item := range []struct {
		file, method string
		canonical    int
		emptyOnly    bool
	}{
		{"run.go", "executeAttempt", 1, true},
		{"review_recovery_restore_supply.go", "restoreReviewOperatorStageV8", 0, false},
		{"review_recovery_restore_supply.go", "restoreReviewOperatorStageWithRoute", 0, false},
		{"review_recovery_restore_supply.go", "restoreSharedReviewSupplyWithRoute", 0, false},
		{"stage_wave_recovery.go", "commitPreparedWaveRecovery", 0, false},
		{"recovery_prepare_operator.go", "commitStageSupply", 0, false},
	} {
		source, err := parser.ParseFile(token.NewFileSet(), filepath.Join(filepath.Dir(here), item.file), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		found, canonical := false, 0
		for _, decl := range source.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != item.method {
				continue
			}
			found = true
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if direct, ok := call.Fun.(*ast.Ident); ok && direct.Name == "parserForStageArtifact" {
					t.Errorf("%s re-runs a stage response parser", item.method)
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, ok := selector.X.(*ast.Ident)
				if !ok {
					return true
				}
				if pkg.Name == "review" && selector.Sel.Name == "Decode" {
					canonical++
				}
				if pkg.Name == "review" && selector.Sel.Name == "Parse" {
					if !item.emptyOnly || len(call.Args) != 1 {
						t.Errorf("%s re-parses Review after admission", item.method)
						return true
					}
					arg, ok := call.Args[0].(*ast.Ident)
					if !ok || arg.Name != "nil" {
						t.Errorf("%s re-parses designated Review bytes", item.method)
					}
				}
				return true
			})
		}
		if !found || canonical != item.canonical {
			t.Errorf("%s: found=%t canonical parsers=%d, want %d", item.method, found, canonical, item.canonical)
		}
	}
}

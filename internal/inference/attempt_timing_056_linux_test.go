//go:build linux

package inference

import (
	"bytes"
	"context"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"
)

// Bind the dynamic bounds controls to the actual native-owner handoff. This
// source assertion avoids adding a test hook to the native owner authority.
func Test056AdmittedTimingNativeHandoff(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "attempt_owner_launch_linux.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var body *ast.BlockStmt
	for _, decl := range file.Decls {
		if f, ok := decl.(*ast.FuncDecl); ok && f.Name.Name == "runNativeOwnedWithIO" {
			body = f.Body
		}
	}
	if body == nil {
		t.Fatal("native launch function missing")
	}
	render := func(n ast.Node) string {
		var b bytes.Buffer
		if err := format.Node(&b, fset, n); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	wanted := map[string]string{
		"startedAt":         "time.Now()",
		"timing":            "timingForAdmittedLimits(limits)",
		"execBound,opBound": "nativeBounds(ctx, timing, startedAt)",
	}
	seen := map[string]int{}
	guarded := map[string]bool{"ctx": true, "limits": true, "startedAt": true, "timing": true, "execBound": true, "opBound": true}
	var root func(ast.Expr) string
	root = func(e ast.Expr) string {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			return root(x.X)
		case *ast.IndexExpr:
			return root(x.X)
		case *ast.StarExpr:
			return root(x.X)
		case *ast.ParenExpr:
			return root(x.X)
		}
		return ""
	}
	var handoff *ast.CallExpr
	var origin, firstPipe token.Pos
	ast.Inspect(body, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok {
			ids := []string{}
			for _, lhs := range a.Lhs {
				ids = append(ids, render(lhs))
			}
			joined := strings.Join(ids, ",")
			if expression, ok := wanted[joined]; ok {
				seen[joined]++
				if len(a.Rhs) != 1 || render(a.Rhs[0]) != expression {
					t.Errorf("unexpected %s assignment", joined)
				}
			}
			if joined == "startedAt" {
				origin = a.Pos()
			}
			for _, lhs := range a.Lhs {
				id := root(lhs)
				if guarded[id] {
					if _, allowed := wanted[joined]; !allowed {
						t.Errorf("unexpected write to %s", render(lhs))
					}
				}
			}
		}
		switch x := n.(type) {
		case *ast.IncDecStmt:
			if guarded[root(x.X)] {
				t.Errorf("unexpected increment of %s", render(x.X))
			}
		case *ast.ValueSpec:
			for _, name := range x.Names {
				if guarded[name.Name] {
					t.Errorf("unexpected declaration of %s", name.Name)
				}
			}
		case *ast.RangeStmt:
			for _, v := range []ast.Expr{x.Key, x.Value} {
				if v != nil && guarded[root(v)] {
					t.Errorf("unexpected range binding %s", render(v))
				}
			}
		case *ast.CallExpr:
			fun := render(x.Fun)
			if (fun == "newPipe" || fun == "ops.pipe") && (firstPipe == token.NoPos || x.Pos() < firstPipe) {
				firstPipe = x.Pos()
			}
			if fun == "prepareAttemptOwner" {
				if handoff != nil {
					t.Error("multiple native handoffs")
				}
				handoff = x
			}
		}
		return true
	})
	for key := range wanted {
		if seen[key] != 1 {
			t.Errorf("assignment %s count=%d", key, seen[key])
		}
	}
	if origin == token.NoPos || firstPipe == token.NoPos || origin >= firstPipe {
		t.Fatal("native origin moved after pipe setup")
	}
	if handoff == nil || len(handoff.Args) != 6 {
		t.Fatal("missing native owner argument list")
	}
	for i, want := range []string{"execBound", "opBound", "timing.grace"} {
		if got := render(handoff.Args[i+3]); got != want {
			t.Errorf("handoff argument %d=%s want %s", i+3, got, want)
		}
	}
}

func Test056AdmittedTimingNativeBounds(t *testing.T) {
	origin := time.Unix(1000, 0)
	timing := timingForAdmittedLimits(Limits{TimeoutMS: 100, TermGraceMS: 50})
	for _, tc := range []struct {
		name                 string
		caller               time.Duration
		bounded              bool
		execution, operation time.Duration
	}{
		{"absent", 0, false, 100 * time.Millisecond, 150 * time.Millisecond},
		{"earlier", 50 * time.Millisecond, true, 50 * time.Millisecond, 50 * time.Millisecond},
		{"between", 125 * time.Millisecond, true, 100 * time.Millisecond, 125 * time.Millisecond},
		{"later", 200 * time.Millisecond, true, 100 * time.Millisecond, 150 * time.Millisecond},
		{"expired", -time.Millisecond, true, -time.Millisecond, -time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.bounded {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, origin.Add(tc.caller))
				defer cancel()
			}
			execution, operation := nativeBounds(ctx, timing, origin)
			if execution.Sub(origin) != tc.execution || operation.Sub(origin) != tc.operation {
				t.Fatalf("native bounds=%v,%v", execution.Sub(origin), operation.Sub(origin))
			}
		})
	}
}

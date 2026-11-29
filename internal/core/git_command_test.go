package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Each Git call of the daemon goes through gitCommand, so it runs the Git that Start resolved
// and not the macOS /usr/bin/git shim (#811): no other daemon code names "git" as a program.
func TestDaemonGitCallsUseGitCommand(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, call := range plainGitCalls(file) {
			t.Errorf("%s: a Git call that does not use gitCommand", fset.Position(call))
		}
	}
	if checked < 10 {
		t.Fatalf("checked %d files, want the package's source files", checked)
	}
}

// The scan finds exec.Command and exec.CommandContext with the program "git".
func TestPlainGitCallsScan(t *testing.T) {
	for src, want := range map[string]int{
		`exec.CommandContext(ctx, "git", "status")`:                    1,
		`exec.Command("git", "status")`:                                1,
		`exec.CommandContext(ctx, platform.GitExecutable(), "status")`: 0,
		`exec.CommandContext(ctx, "tmux", "git")`:                      0,
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", "package core\nfunc f() {\n"+src+"\n}\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(plainGitCalls(file)); got != want {
			t.Errorf("%s: %d calls, want %d", src, got, want)
		}
	}
}

// plainGitCalls returns the position of each exec.Command or exec.CommandContext call in file
// whose program is the literal "git".
func plainGitCalls(file *ast.File) []token.Pos {
	var calls []token.Pos
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != "exec" {
			return true
		}
		program := 0
		switch sel.Sel.Name {
		case "Command":
		case "CommandContext":
			program = 1
		default:
			return true
		}
		if len(call.Args) > program {
			if lit, ok := call.Args[program].(*ast.BasicLit); ok && lit.Value == `"git"` {
				calls = append(calls, call.Pos())
			}
		}
		return true
	})
	return calls
}

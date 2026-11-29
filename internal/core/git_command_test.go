package core

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

// Start finishes its Git lookup before it listens, so no request runs the macOS Git shim
// (#811): the lookup finds the daemon's address closed, and it has ended when Start returns.
func TestStartResolvesGitBeforeItListens(t *testing.T) {
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := probe.Addr().String()
	probe.Close()
	var ended, listening atomic.Bool
	previous := resolveGit
	t.Cleanup(func() { resolveGit = previous })
	resolveGit = func(context.Context) {
		time.Sleep(200 * time.Millisecond)
		if conn, err := net.DialTimeout("tcp", address, 100*time.Millisecond); err == nil {
			conn.Close()
			listening.Store(true)
		}
		ended.Store(true)
	}
	root := filepath.Join(t.TempDir(), "state")
	seedState(t, root)
	d, err := Start(Config{StateDir: root, Listen: []string{address}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	})
	if !ended.Load() || listening.Load() {
		t.Fatalf("lookup ended %v before Start returned, daemon listening during the lookup %v", ended.Load(), listening.Load())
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

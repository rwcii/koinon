package setup

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rwcii/koinon/internal/library"
	"github.com/rwcii/koinon/internal/platform"
)

const agyPathCheckout = `command(regex:git checkout [A-Za-z0-9_][A-Za-z0-9_./@~^+:-]* -- [A-Za-z0-9_./+@-]+)`

var agyGitReviewRules = []string{
	"command(git worktree add)",
	"command(git worktree remove)",
	"command(git worktree prune)",
	"command(git diff)",
	"command(git apply)",
	agyPathCheckout,
}

func agyPermissions(checkCommands []string) []string {
	rules := append(slices.Clone(AgyPermissions), agyGitReviewRules...)
	for _, command := range checkCommands {
		rule := "command(" + command + ")"
		covered := slices.ContainsFunc(agyCoveringRules(rule), func(prefix string) bool {
			return slices.Contains(rules, prefix)
		})
		if !slices.Contains(rules, rule) && !covered {
			rules = append(rules, rule)
		}
	}
	return rules
}

// Agy matches literal command prefixes on token boundaries. Preserve existing broader
// grants when they already cover one of the recommended literal commands.
func agyCoveringRules(rule string) []string {
	if rule == agyPathCheckout {
		return []string{"command(*)", "command(git)", "command(git checkout)"}
	}
	command, ok := strings.CutPrefix(rule, "command(")
	if !ok {
		return nil
	}
	words := strings.Fields(strings.TrimSuffix(command, ")"))
	covering := []string{"command(*)"}
	for end := 1; end < len(words); end++ {
		covering = append(covering, "command("+strings.Join(words[:end], " ")+")")
	}
	return covering
}

// AgyProjectCheckCommands reads the current worktree's check facts once so install and
// setup can offer the same commands they later add. Outside Git there are no project rules.
func AgyProjectCheckCommands(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, platform.GitExecutable(), "rev-parse", "--show-toplevel")
	cmd.WaitDelay = 100 * time.Millisecond
	output, err := cmd.Output()
	if err != nil {
		return nil
	}
	root := strings.TrimSuffix(string(output), "\n")
	if !filepath.IsAbs(root) {
		return nil
	}
	return agyCheckCommands(root)
}

var agyCheckLine = regexp.MustCompile(`^(\./)?[A-Za-z0-9_][A-Za-z0-9_./+-]*( +[A-Za-z0-9_./+@:=,-]+)+$`)

func agyCheckCommands(root string) []string {
	catalog, err := library.Embedded("")
	if err != nil {
		return nil
	}
	index := slices.IndexFunc(catalog.Items, func(item library.Item) bool { return item.ID == "skill.check" })
	if index < 0 || catalog.Items[index].Facts == nil {
		return nil
	}
	schema := catalog.Items[index].Facts
	repository, err := library.OpenReadRoot(root)
	if err != nil {
		return nil
	}
	defer repository.Close()
	data, err := repository.ReadRegular(schema.Filename, library.MaxItemBytes)
	if err != nil {
		return nil
	}
	facts, err := library.ParseFactValues(data, "check", schema)
	if err != nil {
		return nil
	}
	var commands []string
	checks := facts.Fields["Required checks"]
	if strings.HasPrefix(checks, "```") {
		_, checks, _ = strings.Cut(checks, "\n")
	}
	for _, line := range strings.Split(checks, "\n") {
		line = strings.TrimSpace(line)
		if !agyCheckLine.MatchString(line) {
			break
		}
		words := strings.Fields(line)
		switch strings.Join(words[:2], " ") {
		case "go test", "go vet", "gofmt -l":
			words = words[:2]
		}
		command := strings.Join(words, " ")
		if !slices.Contains(commands, command) {
			commands = append(commands, command)
		}
	}
	return commands
}

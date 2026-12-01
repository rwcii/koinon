package setup

import (
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rwcii/koinon/internal/library"
	"github.com/rwcii/koinon/internal/platform"
)

const (
	agyGitRef       = `[A-Za-z0-9_][A-Za-z0-9_./@~^+:-]*`
	agyGitPath      = `[A-Za-z0-9_./][A-Za-z0-9_./+@~-]*`
	agyPatchPath    = `[A-Za-z0-9_][A-Za-z0-9_./+@~-]*`
	agyLocalPackage = `\.(|/[A-Za-z0-9_./+-]+)`
	agyTestFlag     = `(-race|-v|-short|-failfast|-count[ =][0-9]+|-p[ =][0-9]+|-timeout[ =][0-9]+(ms|s|m|h)|-run[ =][A-Za-z0-9_/^]+[$]?)`
)

type agyCommandGrant struct {
	command string
	args    string
}

func (g agyCommandGrant) pattern() string { return "^" + g.command + g.args + "$" }

func (g agyCommandGrant) rule() string {
	// Literal spaces split Antigravity regex rules into prefix tokens. Escape spaces
	// so the anchors apply to the full command.
	return "command(regex:" + strings.ReplaceAll(g.pattern(), " ", `\x20`) + ")"
}

var agyGitReviewGrants = []agyCommandGrant{
	{"git worktree add", ` --detach ` + agyGitPath + " " + agyGitRef},
	{"git worktree remove", `( --)? ` + agyGitPath},
	{"git worktree prune", ""},
	{"git diff", `( (--check|--stat|--name-only|--name-status|--cached))*( ` + agyGitRef + `){0,2}( --( ` + agyGitPath + `)*)?`},
	{"git apply", `( (-- )?` + agyPatchPath + `)?`},
	{"git checkout", " " + agyGitRef + " -- " + agyGitPath},
}

var agyProjectGrants = []agyCommandGrant{
	{"go test", "( (" + agyTestFlag + "|" + agyLocalPackage + "))*"},
	{"go vet", "( " + agyLocalPackage + ")*"},
	{"gofmt -l", "( " + agyGitPath + ")+"},
}

var agyProjectPatterns = func() []*regexp.Regexp {
	patterns := make([]*regexp.Regexp, len(agyProjectGrants))
	for i, grant := range agyProjectGrants {
		patterns[i] = regexp.MustCompile(grant.pattern())
	}
	return patterns
}()

// AgyCheckFacts is the result of reading the current worktree's check facts. Only the
// built-in project grants can be selected by the file.
type AgyCheckFacts struct {
	Source   string
	Note     string
	required []agyCommandGrant
}

func (facts AgyCheckFacts) rules() []string {
	var rules []string
	for _, grant := range facts.required {
		rules = append(rules, grant.rule())
	}
	return rules
}

func agyPermissions(facts AgyCheckFacts) []string {
	rules := slices.Clone(AgyPermissions)
	for _, grant := range agyGitReviewGrants {
		rules = append(rules, grant.rule())
	}
	return append(rules, facts.rules()...)
}

// Preserve existing grants that already cover a recommended command. For a regex
// grant, use its literal command prefix to find broader native allow rules.
func agyCoveringRules(rule string) []string {
	command, ok := strings.CutPrefix(rule, "command(")
	if !ok {
		return nil
	}
	command = strings.TrimSuffix(command, ")")
	if strings.HasPrefix(command, "regex:") {
		for _, grants := range [][]agyCommandGrant{agyGitReviewGrants, agyProjectGrants} {
			for _, grant := range grants {
				if rule == grant.rule() {
					return agyPrefixes(grant.command, true)
				}
			}
		}
	}
	return agyPrefixes(command, false)
}

func agyPrefixes(command string, includeExact bool) []string {
	words := strings.Fields(command)
	covering := []string{"command(*)"}
	limit := len(words)
	if includeExact {
		limit++
	}
	for end := 1; end < limit; end++ {
		covering = append(covering, "command("+strings.Join(words[:end], " ")+")")
	}
	return covering
}

// ReadAgyCheckFacts takes one snapshot so setup offers the same rules it adds.
func ReadAgyCheckFacts(ctx context.Context) AgyCheckFacts {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, platform.GitExecutable(), "rev-parse", "--show-toplevel")
	cmd.WaitDelay = 100 * time.Millisecond
	output, err := cmd.Output()
	switch {
	case ctx.Err() != nil:
		return AgyCheckFacts{Note: "Git worktree lookup did not finish. Project check rules were skipped."}
	case err != nil:
		return AgyCheckFacts{Note: "Git could not identify a worktree. Project check rules were skipped."}
	}
	root := strings.TrimSuffix(string(output), "\n")
	if !filepath.IsAbs(root) {
		return AgyCheckFacts{Note: "Git did not return an absolute worktree path. Project check rules were skipped."}
	}
	return agyCheckFacts(root)
}

func agyCheckFacts(root string) AgyCheckFacts {
	const filename = ".koinon/skills/check.md"
	result := AgyCheckFacts{Source: filepath.Join(root, filename)}
	readError := "Could not read the project check facts. Project check rules were skipped."
	catalog, err := library.Embedded("")
	if err != nil {
		result.Note = readError
		return result
	}
	index := slices.IndexFunc(catalog.Items, func(item library.Item) bool { return item.ID == "skill.check" })
	if index < 0 || catalog.Items[index].Facts == nil {
		result.Note = readError
		return result
	}
	repository, err := library.OpenReadRoot(root)
	if err != nil {
		result.Note = readError
		return result
	}
	defer repository.Close()
	data, err := repository.ReadRegular(filename, library.MaxItemBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return AgyCheckFacts{}
	}
	if err != nil {
		result.Note = readError
		return result
	}
	facts, err := library.ParseFactValues(data, "check", catalog.Items[index].Facts)
	if err != nil {
		result.Note = "The project check facts are invalid. Project check rules were skipped."
		return result
	}
	for _, line := range strings.Split(facts.Fields["Required checks"], "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "- ")
		for i, pattern := range agyProjectPatterns {
			if pattern.MatchString(line) && !slices.Contains(result.required, agyProjectGrants[i]) {
				result.required = append(result.required, agyProjectGrants[i])
			}
		}
	}
	if len(result.required) == 0 {
		result.Note = "The project check facts contain no supported agy checks."
	}
	return result
}

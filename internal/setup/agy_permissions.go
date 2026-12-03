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

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/library"
	"github.com/rwcii/koinon/internal/platform"
	"github.com/rwcii/koinon/internal/reviewtree"
)

const (
	agyGitRefPart = `[A-Za-z0-9_][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)*`
	agyGitCommit  = agyGitRefPart + `(/` + agyGitRefPart + `)*([~^][0-9]*)*`
	agyGoDuration = `(0|([0-9]+(\.[0-9]+)?(ns|us|ms|s|m|h))+)`
	agyGoTimeout  = ` -timeout ` + agyGoDuration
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

// The shared review check takes an optional commit range and no path arguments
// (#846, PDR 003 Decision 4).
var agyGitReviewGrant = agyCommandGrant{"git diff --check", "( " + agyGitCommit + `\.\.\.?` + agyGitCommit + `)?`}

const agyReviewPath = ` ([A-Za-z0-9._/-]+|'[^'\r\n]+')`

var agyReviewTreeGrants = []agyCommandGrant{
	{"koinon review-worktree add", " " + reviewtree.CommitPattern},
	{"koinon review-worktree remove", " " + reviewtree.IDPattern},
	{"koinon review-worktree apply", " " + reviewtree.IDPattern + agyReviewPath},
	{"koinon review-worktree checkout", " " + reviewtree.IDPattern + " " + reviewtree.CommitPattern + agyReviewPath},
}

// agyReviewScratchGrant removes known harness files under the fixed review directory (#836).
// The path is one absolute checkout path. It does not match a target made of shell variables.
var agyReviewScratchGrant = agyCommandGrant{
	"rm -rf --",
	` (/[A-Za-z0-9._-]+)+/\.cache/koinon/review-worktrees/` + reviewtree.IDPattern + `/checkout/[A-Za-z0-9._/-]+`,
}

func agyBasePermissions() []string {
	rules := []string{"mcp(koinon/*)", "command(koinon guide --agent agy)", agyVerdictRule,
		"command(git worktree prune)", "command(git worktree list)", "command(git branch -d)"}
	for _, grant := range agyReviewTreeGrants {
		rules = append(rules, grant.rule())
	}
	return append(rules, agyReviewScratchGrant.rule())
}

// Project facts select only these exact commands (#846, PDR 003 Decision 4).
var agyProjectGrants = []agyCommandGrant{
	{"go test", `( -race(` + agyGoTimeout + `)?|` + agyGoTimeout + `( -race)?)? \./\.\.\.`},
	{"go vet", ` \./\.\.\.`},
	{"gofmt -l", ` \.`},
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
	rules := append(slices.Clone(AgyPermissions), agyGitReviewGrant.rule())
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
		if rule == agyVerdictRule {
			return agyPrefixes("koinon verdict exec", true)
		}
		if rule == agyGitReviewGrant.rule() {
			return agyPrefixes(agyGitReviewGrant.command, true)
		}
		for _, grant := range agyProjectGrants {
			if rule == grant.rule() {
				return agyPrefixes(grant.command, true)
			}
		}
		for _, grant := range agyReviewTreeGrants {
			if rule == grant.rule() {
				return agyPrefixes(grant.command, true)
			}
		}
		if rule == agyReviewScratchGrant.rule() {
			return agyPrefixes(agyReviewScratchGrant.command, true)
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
	cmd.Env = append(core.CleanGitEnvironment(), "LC_ALL=C")
	cmd.WaitDelay = 100 * time.Millisecond
	output, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return AgyCheckFacts{Note: "Git worktree lookup did not finish. Project check rules were skipped."}
	case errors.Is(err, exec.ErrNotFound):
		return AgyCheckFacts{}
	case errors.As(err, &exit) && (strings.Contains(string(exit.Stderr), "not a git repository") ||
		strings.Contains(string(exit.Stderr), "must be run in a work tree") ||
		strings.Contains(string(exit.Stderr), "xcode-select: note: No developer tools were found")):
		return AgyCheckFacts{}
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
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			line = strings.TrimSpace(line[2:])
		}
		if strings.HasPrefix(line, "`") && strings.HasSuffix(line, "`") && strings.Count(line, "`") == 2 {
			line = strings.TrimSpace(line[1 : len(line)-1])
		}
		for i, pattern := range agyProjectPatterns {
			if pattern.MatchString(line) && !slices.Contains(result.required, agyProjectGrants[i]) {
				result.required = append(result.required, agyProjectGrants[i])
			}
		}
	}
	return result
}

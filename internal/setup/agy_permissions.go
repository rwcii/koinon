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
	agyGitRefPart     = `[A-Za-z0-9_][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)*`
	agyGitCommit      = agyGitRefPart + `(/` + agyGitRefPart + `)*([~^][0-9]*)*`
	agyGoDuration     = `(0|([0-9]+(\.[0-9]+)?(ns|us|ms|s|m|h))+)`
	agyGoTimeout      = ` -timeout ` + agyGoDuration
	agyFocusedTimeout = ` -timeout [1-9][0-9]*[smh]`
	agySafeSeg        = `[A-Za-z0-9_][A-Za-z0-9_.-]*`
	agyGoPkgArg       = `(\./\.\.\.|\./` + agySafeSeg + `(/` + agySafeSeg + `)*(/\.\.\.)?)`
	agyGoPkgList      = `( ` + agyGoPkgArg + `)+`
	agyGoRunFlag      = ` -run '[A-Za-z0-9_^$|]+'`
	agyGoTestFlag     = `( -race| -v| -count=[0-9]+|` + agyFocusedTimeout + `|` + agyGoRunFlag + `)*`
)

var agySafeRootPattern = regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`)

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

// agyFocusedGoCheckGrant builds one anchored rule for focused `go test` and `go vet`
// checks inside mainRoot, with separate flag branches so test flags never match vet (#877).
// Only clean absolute paths in a shell-safe literal alphabet without `..` are accepted.
func agyFocusedGoCheckGrant(mainRoot string) (agyCommandGrant, bool) {
	if !filepath.IsAbs(mainRoot) || !agySafeRootPattern.MatchString(mainRoot) {
		return agyCommandGrant{}, false
	}
	clean := filepath.Clean(mainRoot)
	if clean != mainRoot || slices.Contains(strings.Split(clean, "/"), "..") {
		return agyCommandGrant{}, false
	}
	cFlag := `( -C ` + regexp.QuoteMeta(clean) + `(/` + agySafeSeg + `)*)?`
	testBranch := `test` + cFlag + agyGoTestFlag + agyGoPkgList
	vetBranch := `vet` + cFlag + agyGoPkgList
	return agyCommandGrant{
		command: `(nice -n 19 )?go`,
		args:    ` (` + testBranch + `|` + vetBranch + `)`,
	}, true
}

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
		if rule == agyGitReviewGrant.rule() {
			return agyPrefixes(agyGitReviewGrant.command, true)
		}
		for _, grant := range agyProjectGrants {
			if rule == grant.rule() {
				return agyPrefixes(grant.command, true)
			}
		}
		return []string{"command(*)"}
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
		strings.Contains(string(exit.Stderr), "must be run in a work tree")):
		return AgyCheckFacts{}
	case err != nil:
		return AgyCheckFacts{Note: "Git could not identify a worktree. Project check rules were skipped."}
	}
	root := strings.TrimSuffix(string(output), "\n")
	if !filepath.IsAbs(root) {
		return AgyCheckFacts{Note: "Git did not return an absolute worktree path. Project check rules were skipped."}
	}
	mainRoot := resolveMainCheckout(ctx, root)
	return agyCheckFactsWithRoot(root, mainRoot)
}

func resolveMainCheckout(ctx context.Context, worktreeRoot string) string {
	cmd := exec.CommandContext(ctx, platform.GitExecutable(), "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	cmd.Env = append(core.CleanGitEnvironment(), "LC_ALL=C")
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(parts) != 2 {
		return ""
	}
	gitDir, common := parts[0], parts[1]
	if !filepath.IsAbs(common) || filepath.Base(common) != ".git" {
		return ""
	}
	resolvedRoot, err := filepath.EvalSymlinks(worktreeRoot)
	if err != nil || !filepath.IsAbs(resolvedRoot) {
		return ""
	}
	resolvedGitDir, err := filepath.EvalSymlinks(gitDir)
	if err != nil || !filepath.IsAbs(resolvedGitDir) {
		return ""
	}
	resolvedCommon, err := filepath.EvalSymlinks(common)
	if err != nil || !filepath.IsAbs(resolvedCommon) {
		return ""
	}
	resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(common))
	if err != nil || !filepath.IsAbs(resolvedParent) {
		return ""
	}
	if resolvedGitDir == resolvedCommon {
		if resolvedRoot != resolvedParent {
			return ""
		}
		return resolvedParent
	}
	check := exec.CommandContext(ctx, platform.GitExecutable(), "-C", resolvedParent,
		"rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir", "--is-inside-work-tree")
	check.Env = append(core.CleanGitEnvironment(), "LC_ALL=C")
	check.WaitDelay = 100 * time.Millisecond
	checkOut, err := check.Output()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(string(checkOut), "\n"), "\n")
	if len(lines) != 4 || lines[3] != "true" {
		return ""
	}
	resolvedTop, err := filepath.EvalSymlinks(lines[0])
	if err != nil || resolvedTop != resolvedParent {
		return ""
	}
	resolvedParentGitDir, err := filepath.EvalSymlinks(lines[1])
	if err != nil || resolvedParentGitDir != resolvedCommon {
		return ""
	}
	resolvedParentCommon, err := filepath.EvalSymlinks(lines[2])
	if err != nil || resolvedParentCommon != resolvedCommon {
		return ""
	}
	return resolvedParent
}

func agyCheckFacts(root string) AgyCheckFacts {
	return agyCheckFactsWithRoot(root, "")
}

func agyCheckFactsWithRoot(root, mainRoot string) AgyCheckFacts {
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
	if mainRoot != "" && slices.Contains(result.required, agyProjectGrants[0]) && slices.Contains(result.required, agyProjectGrants[1]) {
		resolvedRoot, rootErr := filepath.EvalSymlinks(root)
		resolvedMain, mainErr := filepath.EvalSymlinks(mainRoot)
		if rootErr == nil && mainErr == nil {
			if resolvedMain == resolvedRoot || mainCheckoutSelectsFocusedChecks(resolvedMain, catalog.Items[index].Facts) {
				if focused, ok := agyFocusedGoCheckGrant(resolvedMain); ok {
					result.required = append(result.required, focused)
				}
			}
		}
	}
	return result
}

func mainCheckoutSelectsFocusedChecks(mainRoot string, schema *library.Facts) bool {
	const filename = ".koinon/skills/check.md"
	repository, err := library.OpenReadRoot(mainRoot)
	if err != nil {
		return false
	}
	defer repository.Close()
	data, err := repository.ReadRegular(filename, library.MaxItemBytes)
	if err != nil {
		return false
	}
	facts, err := library.ParseFactValues(data, "check", schema)
	if err != nil {
		return false
	}
	var hasTest, hasVet bool
	for _, line := range strings.Split(facts.Fields["Required checks"], "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "- ")
		if agyProjectPatterns[0].MatchString(line) {
			hasTest = true
		}
		if agyProjectPatterns[1].MatchString(line) {
			hasVet = true
		}
	}
	return hasTest && hasVet
}

package setup

import (
	"context"
	"errors"
	"io/fs"
	"os"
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

var agyReviewAdd = agyCommandGrant{"koinon review-worktree add", " " + reviewtree.CommitPattern}
var agyReviewRemove = agyCommandGrant{"koinon review-worktree remove", " " + reviewtree.IDPattern}

var agyReviewTreeGrants = []agyCommandGrant{
	agyReviewAdd,
	agyReviewRemove,
	{"koinon review-worktree apply", " " + reviewtree.IDPattern + agyReviewPath},
	{"koinon review-worktree checkout", " " + reviewtree.IDPattern + " " + reviewtree.CommitPattern + agyReviewPath},
}

var agyCleanupGrants = []agyCommandGrant{
	agyReviewAdd,
	{"koinon review-worktree clean", " " + reviewtree.IDPattern + agyReviewPath},
	agyReviewRemove,
	{"koinon review-worktree delete-branch", " " + agyGitRefPart + `(/` + agyGitRefPart + `)*`},
}

func agyBasePermissions() []string {
	rules := []string{"mcp(koinon/*)", "command(koinon guide --agent agy)",
		"command(koinon guide --agent agy --section managed-cycle)", agyVerdictRule,
		"command(git worktree prune)", "command(git worktree list)",
		"command(git status --ignored --short)"}
	for _, grant := range agyCleanupGrants {
		rules = append(rules, grant.rule())
	}
	return rules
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

func agyReviewCacheGoCheckGrant(cacheRoot string) (agyCommandGrant, bool) {
	if !filepath.IsAbs(cacheRoot) {
		return agyCommandGrant{}, false
	}
	clean := filepath.Clean(cacheRoot)
	if clean != cacheRoot || slices.Contains(strings.Split(clean, "/"), "..") {
		return agyCommandGrant{}, false
	}
	for _, r := range clean {
		if r < 0x20 || r == 0x7f || r == '\'' {
			return agyCommandGrant{}, false
		}
	}
	target := regexp.QuoteMeta(clean) + `/` + reviewtree.IDPattern + `/checkout`
	var cFlag string
	if agySafeRootPattern.MatchString(clean) {
		cFlag = ` -C ` + target
	} else {
		cFlag = ` -C '` + target + `'`
	}
	testBranch := `test` + cFlag + agyGoTestFlag + agyGoPkgList
	vetBranch := `vet` + cFlag + agyGoPkgList
	return agyCommandGrant{
		command: `(nice -n 19 )?go`,
		args:    ` (` + testBranch + `|` + vetBranch + `)`,
	}, true
}

func agyFocusedGoCheckGrant(mainRoot string) (agyCommandGrant, bool) {
	if !filepath.IsAbs(mainRoot) {
		return agyCommandGrant{}, false
	}
	clean := filepath.Clean(mainRoot)
	if clean != mainRoot || slices.Contains(strings.Split(clean, "/"), "..") {
		return agyCommandGrant{}, false
	}
	for _, r := range clean {
		if r < 0x20 || r == 0x7f || r == '\'' {
			return agyCommandGrant{}, false
		}
	}
	var cFlag string
	if agySafeRootPattern.MatchString(clean) {
		cFlag = `( -C ` + regexp.QuoteMeta(clean) + `(/` + agySafeSeg + `)*)?`
	} else {
		cFlag = `( -C '` + regexp.QuoteMeta(clean) + `(/` + agySafeSeg + `)*')?`
	}
	testBranch := `test` + cFlag + agyGoTestFlag + agyGoPkgList
	vetBranch := `vet` + cFlag + agyGoPkgList
	return agyCommandGrant{
		command: `(nice -n 19 )?go`,
		args:    ` (` + testBranch + `|` + vetBranch + `)`,
	}, true
}

var exactProjectCheckPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^go test \./\.\.\.$`),
	regexp.MustCompile(`^go test -race -timeout ` + agyGoDuration + ` \./\.\.\.$`),
	regexp.MustCompile(`^go vet \./\.\.\.$`),
	regexp.MustCompile(`^gofmt -l \.$`),
}

type codexCommandRule struct {
	tokens []string
	rule   string
}

func codexPrefixRule(tokens []string) codexCommandRule {
	quoted := make([]string, len(tokens))
	for i, token := range tokens {
		quoted[i] = `"` + token + `"`
	}
	return codexCommandRule{
		tokens: slices.Clone(tokens),
		rule:   `prefix_rule(pattern=[` + strings.Join(quoted, ", ") + `], decision="allow")`,
	}
}

// AgyCheckFacts is the result of reading the current worktree's check facts. Only the
// built-in project grants can be selected by the file.
type AgyCheckFacts struct {
	Source      string
	Note        string
	FocusedNote string
	required    []agyCommandGrant
	commands    []string
}

func (facts AgyCheckFacts) agyNote() string {
	if facts.Note != "" {
		return facts.Note
	}
	return facts.FocusedNote
}

func (facts AgyCheckFacts) rules() []string {
	var rules []string
	for _, grant := range facts.required {
		rules = append(rules, grant.rule())
	}
	return rules
}

func (facts AgyCheckFacts) grokRules() []string {
	var rules []string
	for _, command := range facts.commands {
		rules = append(rules, "Bash("+strings.TrimSuffix(command, ".")+"[.])")
	}
	return rules
}

func (facts AgyCheckFacts) claudeRules() []string {
	var rules []string
	for _, command := range facts.commands {
		rules = append(rules, "Bash("+command+")")
	}
	return rules
}

func (facts AgyCheckFacts) codexRules() []string {
	entries := codexProjectCheckRuleEntries(facts)
	rules := make([]string, len(entries))
	for i, entry := range entries {
		rules[i] = entry.rule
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
		for _, grant := range agyCleanupGrants {
			if rule == grant.rule() {
				return agyPrefixes(grant.command, true)
			}
		}
		for _, grant := range agyReviewTreeGrants {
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
	mainRoot := resolveMainCheckout(ctx, root)
	result := agyCheckFactsWithRoot(root, mainRoot)
	if result.Note == "" &&
		slices.Contains(result.required, agyProjectGrants[0]) &&
		slices.Contains(result.required, agyProjectGrants[1]) {
		if mainRoot == "" {
			result.FocusedNote = "Focused Go check rule was not offered here; run setup from the main checkout with an in-place .git directory to offer it."
		} else if _, ok := agyFocusedGoCheckGrant(mainRoot); !ok {
			result.FocusedNote = "Focused Go check rule was not offered here because the main checkout path contains a single quote or control character."
		}
	}
	return result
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
	if resolvedGitDir != resolvedCommon || resolvedRoot != resolvedParent {
		return ""
	}
	info, err := os.Lstat(filepath.Join(resolvedRoot, ".git"))
	if err != nil || !info.IsDir() {
		return ""
	}
	return resolvedRoot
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
		if slices.ContainsFunc(exactProjectCheckPatterns, func(p *regexp.Regexp) bool { return p.MatchString(line) }) &&
			!slices.Contains(result.commands, line) {
			result.commands = append(result.commands, line)
		}
	}
	if mainRoot != "" && slices.Contains(result.required, agyProjectGrants[0]) && slices.Contains(result.required, agyProjectGrants[1]) {
		if resolved, err := filepath.EvalSymlinks(mainRoot); err == nil {
			if focused, ok := agyFocusedGoCheckGrant(resolved); ok {
				result.required = append(result.required, focused)
			}
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				cacheRoot := filepath.Join(home, ".cache", "koinon", "review-worktrees")
				if reviewFocused, ok := agyReviewCacheGoCheckGrant(cacheRoot); ok {
					result.required = append(result.required, reviewFocused)
				}
			}
		}
	}
	return result
}

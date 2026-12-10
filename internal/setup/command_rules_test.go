package setup

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/core"
)

// proseAfterKoinon are lowercase English words that follow "koinon" in prose
// (such as "the koinon binary" or "from koinon to") rather than a CLI verb.
// Unknown command verbs (such as "koinon future-action") are NOT dropped.
var proseAfterKoinon = map[string]bool{
	"and": true, "binary": true, "commands": true, "server": true, "to": true, "with": true,
}

// notAgentRun are commands that the maintainer runs at a terminal, that a launch or a host hook
// runs, the preflight runner runs, or that only the maintainer's steps name. The guide and the skills name them,
// but an agent does not run them in its own work.
var notAgentRun = [][]string{
	{"install"}, {"uninstall"}, {"upgrade"}, {"import"}, {"setup"}, {"serve"}, {"mcp"},
	{"link"}, {"remote"}, {"dashboard"}, {"maintainer"}, {"recover"}, {"hook"},
	{"participant", "holder"}, {"sessions", "purge"}, {"context", "enable"},
	// Coordinator/runner launcher commands stay out of ordinary agent default rules
	// (PDR 003, Decision 4, 2026-12-07 follow-up).
	{"preflight"}, {"claude"}, {"codex"}, {"grok"}, {"agy"}, {"opencode"}, {"deepseek"},
}

var mentionPattern = regexp.MustCompile(`\bkoinon((?: [a-z][a-z-]*){1,2})`)

type commandMention struct {
	words       []string
	line        string
	commandPath bool
}

// isCommandPathInvocation reports whether one specific koinon invocation on line is a
// DeepSeek / generic command-path alternative rather than a command for another family.
func isCommandPathInvocation(prevLine, line string, matchStart, matchEnd int) bool {
	tail := line[matchStart:]
	after := line[matchEnd:]
	inBacktick := matchStart > 0 && line[matchStart-1] == '`'
	if inBacktick {
		if end := strings.IndexByte(tail, '`'); end >= 0 {
			after = tail[end+1:]
			tail = tail[:end]
		}
	} else if end := commandInvocationEnd(tail); end >= 0 {
		tail = tail[:end]
	}
	if strings.Contains(tail, "--as deepseek:") || strings.Contains(tail, "--as FAMILY:") {
		return true
	}
	if strings.HasPrefix(after, " on the command path") {
		return true
	}
	prefix := strings.TrimSpace(line[:matchStart])
	if inBacktick {
		prefix = strings.TrimSpace(line[:matchStart-1])
	}
	if strings.HasSuffix(prefix, "(CLI:") {
		return true
	}
	if prefix == "" && strings.HasSuffix(strings.TrimSpace(prevLine), "(CLI:") && strings.Contains(line[matchStart:], ")") {
		return true
	}
	return false
}

// commandInvocationEnd is the first terminator outside brackets. Dots inside
// [MEMBER ...] are not the end of a koinon monitor example.
func commandInvocationEnd(tail string) int {
	depth := 0
	for i, r := range tail {
		switch r {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ')', '.', ';', ',', '\n':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// koinonMentions lists each koinon command that text names, with its line.
func koinonMentions(text string) []commandMention {
	var mentions []commandMention
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		prevLine := ""
		if i > 0 {
			prevLine = lines[i-1]
		}
		for _, idx := range mentionPattern.FindAllStringSubmatchIndex(line, -1) {
			start := idx[0]
			if start > 0 && strings.ContainsRune("./-_", rune(line[start-1])) {
				continue
			}
			words := strings.Fields(line[idx[2]:idx[3]])
			explicit := (start > 0 && line[start-1] == '`') ||
				strings.HasSuffix(strings.ToLower(strings.TrimSpace(line[:start])), "run")
			if !explicit && proseAfterKoinon[words[0]] {
				continue
			}
			mentions = append(mentions, commandMention{
				words:       words,
				line:        line,
				commandPath: isCommandPathInvocation(prevLine, line, start, idx[1]),
			})
		}
	}
	return mentions
}

func hasPrefixWords(words, prefix []string) bool {
	return len(prefix) <= len(words) && slices.Equal(words[:len(prefix)], prefix)
}

// commandWords are the leading command words of a rule's koinon command, up to the first
// argument, flag, glob or pattern.
func commandWords(command string) []string {
	var words []string
	for _, word := range strings.Fields(command) {
		if !regexp.MustCompile(`^[a-z][a-z-]*$`).MatchString(word) {
			break
		}
		words = append(words, word)
	}
	return words
}

// installedKoinonCommands are the koinon command words that a family's installed rules allow,
// read from the rules that install and setup write.
func installedKoinonCommands(t *testing.T, family string) [][]string {
	t.Helper()
	var commands [][]string
	add := func(command string) {
		if rest, ok := strings.CutPrefix(command, "koinon "); ok {
			if words := commandWords(rest); len(words) > 0 {
				commands = append(commands, words)
			}
		}
	}
	switch family {
	case "claude":
		for _, rule := range ClaudePermissions {
			if inner, ok := strings.CutPrefix(rule, "Bash("); ok {
				add(strings.TrimSuffix(strings.TrimSuffix(inner, ")"), ":*"))
			}
		}
	case "codex":
		all := AgyCheckFacts{commands: []string{"go test ./...", "go test -race -timeout 30m ./...", "go vet ./...", "gofmt -l ."}}
		entries := append([]codexCommandRule{codexPrefixRule([]string{"koinon", "verdict", "exec"})}, codexCleanupRuleEntries...)
		for _, entry := range append(entries, codexProjectCheckRuleEntries(all)...) {
			add(strings.Join(entry.tokens, " "))
		}
	case "grok":
		for _, rule := range GrokDefaultPermissions {
			if inner, ok := strings.CutPrefix(rule, "Bash("); ok {
				add(strings.TrimSuffix(inner, ")"))
			}
		}
	case "agy":
		for _, rule := range AgyPermissions {
			inner, ok := strings.CutPrefix(rule, "command(")
			if !ok {
				continue
			}
			inner = strings.TrimSuffix(inner, ")")
			if pattern, ok := strings.CutPrefix(inner, "regex:^"); ok {
				inner = strings.ReplaceAll(pattern, `\x20`, " ")
			}
			add(inner)
		}
	case "opencode":
		for _, command := range openCodeBashAllows {
			add(command)
		}
	case "deepseek":
	default:
		t.Fatalf("no installed rules known for family %s", family)
	}
	return commands
}

// recordedCommandExceptions are the narrow commands explicitly left out of a family's
// installed rules by a recorded maintainer decision. Prose such as "asks first" does not
// bypass the rule check (PDR 003, Decision 4, 2026-12-07 follow-up).
var recordedCommandExceptions = map[string][][]string{
	// PDR 003 Decision 4 (2026-12-06): "koinon sessions stays out".
	"claude": {{"sessions"}},
	// PDR 003 Decision 4: apply and checkout are opt-in session-only review grants.
	"agy": {{"review-worktree", "apply"}, {"review-worktree", "checkout"}},
}

// deepseekCommandPathCommands is the fixed inventory of DeepSeek command-path commands
// (DeepSeek has no persistent permission file; independent of the guide text under test).
var deepseekCommandPathCommands = [][]string{
	{"register"}, {"peers"}, {"library", "list"}, {"library", "read"}, {"library", "state"},
	{"room", "list"}, {"room", "members"}, {"room", "read"}, {"room", "post"},
	{"decision", "list"}, {"decision", "get"}, {"decision", "create"}, {"decision", "edit"},
	{"decision", "history"}, {"decision", "pending"}, {"decision", "ack"}, {"decision", "close"},
	{"decision", "restore"}, {"decision", "withdraw"}, {"decision", "export"},
	{"peer-status"}, {"send"}, {"inbox"}, {"ack"},
	{"cycle-orient"}, {"cycle-status"}, {"cycle-ready"}, {"cycle-pickup"},
	{"monitor", "team"}, {"monitor", "pr"}, {"monitor", "list"}, {"monitor", "reset"},
	{"guide"}, {"review-worktree"}, {"verdict", "exec"},
}

// unruledAgentCommands lists each koinon command that text tells a family's agent to run
// that the family's installed rules (or an explicit recorded exception) do not allow.
func unruledAgentCommands(t *testing.T, family, guide, text string) []string {
	t.Helper()
	installed := installedKoinonCommands(t, family)
	if family == "deepseek" {
		installed = deepseekCommandPathCommands
	}
	exceptions := recordedCommandExceptions[family]
	var unruled []string
	for _, mention := range koinonMentions(text) {
		if slices.ContainsFunc(notAgentRun, func(p []string) bool { return hasPrefixWords(mention.words, p) }) {
			continue
		}
		if family != "deepseek" && mention.commandPath {
			continue
		}
		if slices.ContainsFunc(installed, func(p []string) bool { return hasPrefixWords(mention.words, p) }) {
			continue
		}
		// A mention that names a group, such as "koinon review-worktree", is covered when the rules
		// allow a command of that group.
		if slices.ContainsFunc(installed, func(p []string) bool { return hasPrefixWords(p, mention.words) }) {
			continue
		}
		if slices.ContainsFunc(exceptions, func(p []string) bool { return hasPrefixWords(mention.words, p) }) {
			continue
		}
		unruled = append(unruled, "koinon "+strings.Join(mention.words, " ")+" in: "+strings.TrimSpace(mention.line))
	}
	return unruled
}

// The guide and the skills name only commands that the family's installed rules allow, or an
// explicit recorded exception (#961, sprint 2026-12-06 Guide and rules agree).
func TestGuideAndSkillCommandsMatchInstalledRules(t *testing.T) {
	skills, err := filepath.Glob(filepath.Join("..", "..", "agents", "skills", "*", "SKILL.md"))
	if err != nil || len(skills) == 0 {
		t.Fatalf("no skills found: %v", err)
	}
	for _, family := range core.SupportedFamilies() {
		t.Run(family, func(t *testing.T) {
			var guide strings.Builder
			if err := writeAllGuideSections(family, &guide); err != nil {
				t.Fatal(err)
			}
			texts := map[string]string{"guide": guide.String()}
			for _, path := range skills {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				texts[filepath.Base(filepath.Dir(path))] = string(raw)
			}
			for name, text := range texts {
				for _, problem := range unruledAgentCommands(t, family, guide.String(), text) {
					t.Errorf("%s: %s", name, problem)
				}
			}
		})
	}
}

// Every family with persistent installed rules must allow the Git review/cleanup commands
// required by the guide and review skills (#961).
func TestInstalledRulesCoverGitCleanupCommands(t *testing.T) {
	want := []struct {
		family string
		rules  []string
		need   []string
	}{
		{"claude", ClaudePermissions, []string{"Bash(git worktree prune)", "Bash(git worktree list)", "Bash(git status --ignored --short)", "Bash(git diff --check)"}},
		{"agy", AgyPermissions, []string{"command(git worktree prune)", "command(git worktree list)", "command(git status --ignored --short)"}},
		{"grok", GrokDefaultPermissions, []string{"Bash(git worktree list*)", "Bash(git status*)", "Bash(git diff*)", "Bash(git -C * ls-files*)"}},
		{"opencode", openCodeBashAllows, []string{"git worktree prune", "git worktree list", "git status --ignored --short", "git diff --check"}},
	}
	for _, tc := range want {
		for _, rule := range tc.need {
			if !slices.Contains(tc.rules, rule) {
				t.Errorf("%s missing required Git cleanup/review rule %q", tc.family, rule)
			}
		}
	}
	for _, tokens := range [][]string{
		{"koinon", "guide", "--agent", "codex"},
		{"git", "worktree", "prune"},
		{"git", "worktree", "list"},
		{"git", "status", "--ignored", "--short"},
	} {
		if !slices.ContainsFunc(codexCleanupRuleEntries, func(e codexCommandRule) bool { return slices.Equal(e.tokens, tokens) }) {
			t.Errorf("codex missing required rule %v", tokens)
		}
	}
}

func TestGuideSectionCommandsAreAllowed(t *testing.T) {
	var names []string
	for _, name := range guideSectionOrder {
		if name != "" {
			names = append(names, name)
		}
	}
	const sectionGlob = "koinon guide --agent opencode --section *"
	if !slices.Contains(openCodeBashAllows, sectionGlob) {
		t.Fatalf("opencode rules lack %q", sectionGlob)
	}
	var opencode strings.Builder
	if err := GuideSection("opencode", "family", &opencode); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		command := "koinon guide --agent opencode --section " + name
		if !openCodeWildcardMatches(sectionGlob, command) {
			t.Errorf("opencode rule does not allow %s", command)
		}
		if !strings.Contains(opencode.String(), sectionGlob) {
			t.Fatal("opencode family guide omits the section rule")
		}
	}
	rule := agyGuideSectionRule()
	if !slices.Contains(AgyPermissions, rule) {
		t.Fatal("agy rules lack the guide section rule")
	}
	pattern := strings.TrimSuffix(strings.TrimPrefix(rule, "command(regex:"), ")")
	pattern = strings.ReplaceAll(pattern, `\x20`, " ")
	re := regexp.MustCompile(pattern)
	for _, name := range names {
		command := "koinon guide --agent agy --section " + name
		if !re.MatchString(command) {
			t.Errorf("agy rule does not allow %s", command)
		}
	}
	var deepseek strings.Builder
	if err := GuideSection("deepseek", "family", &deepseek); err != nil {
		t.Fatal(err)
	}
	text := deepseek.String()
	for _, name := range names {
		command := "koinon guide --agent deepseek --section " + name
		if !strings.Contains(text, command) {
			t.Errorf("deepseek family guide omits %s", command)
		}
	}
}

func TestUnruledAgentCommandControl(t *testing.T) {
	const prose = "### Recommended permissions\nkoinon delivery asks first.\nkoinon delivery runs without an approval prompt.\n"
	if got := unruledAgentCommands(t, "claude", prose, "Run koinon peers --json.\nRun koinon sessions list.\n"); len(got) != 0 {
		t.Fatalf("allowed and recorded-exception commands reported: %v", got)
	}
	// Prose saying "asks first" or "without an approval prompt" must NOT exempt an unruled command.
	got := unruledAgentCommands(t, "claude", prose, "Run koinon delivery 12 to read the state.\n")
	if len(got) != 1 || !strings.HasPrefix(got[0], "koinon delivery") {
		t.Fatalf("an unlisted command was not reported despite asks-first prose: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", prose, "Run koinon monitor list --as FAMILY:ID.\n"); len(got) != 0 {
		t.Fatalf("a command path form was reported: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", prose, "Run koinon monitor list.\n"); len(got) != 1 {
		t.Fatalf("an unlisted Grok command was not reported: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", prose, "Read the inbox (CLI:\n`koinon inbox --limit 5`).\n"); len(got) != 0 {
		t.Fatalf("a wrapped command path form was reported: %v", got)
	}
	if got := unruledAgentCommands(t, "codex", prose, "Read koinon guide --agent codex.\n"); len(got) != 0 {
		t.Fatalf("installed codex guide rule was reported: %v", got)
	}
	if got := unruledAgentCommands(t, "codex", prose, "Run koinon delivery 12.\n"); len(got) != 1 {
		t.Fatalf("an unlisted Codex command was not reported despite prose: %v", got)
	}
	if got := unruledAgentCommands(t, "deepseek", "", "Run koinon delivery 12.\n"); len(got) != 1 {
		t.Fatalf("an undocumented DeepSeek command was not reported: %v", got)
	}
	// Explicit non-DeepSeek --as invocations, unrelated preceding CLI: lines, and unknown
	// verbs must all be reported rather than silently skipped.
	if got := unruledAgentCommands(t, "grok", prose, "Run koinon delivery 12 --as grok:session.\n"); len(got) != 1 {
		t.Fatalf("explicit --as grok invocation was skipped: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", prose, "Use --repository (CLI: --repository).\nRun koinon delivery 12.\n"); len(got) != 1 {
		t.Fatalf("unrelated CLI: line suppressed next-line invocation: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", prose, "Run koinon future-action.\n"); len(got) != 1 {
		t.Fatalf("unknown verb was dropped instead of reported: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", prose, "Run `koinon delivery 12 --as grok:session`. DeepSeek uses `koinon inbox` on the command path.\n"); len(got) != 1 || !strings.HasPrefix(got[0], "koinon delivery") {
		t.Fatalf("later command-path qualifier exempted earlier invocation on same line: %v", got)
	}
}

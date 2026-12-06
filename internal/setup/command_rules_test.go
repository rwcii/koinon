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

// knownCommands are the top-level words that cmd/koinon dispatches, with the launchers.
var knownCommands = map[string]bool{}

func init() {
	for _, word := range strings.Fields(`setup guide hook register memory recover work claim library
		preflight review-worktree check-run room monitor decision verdict context doctor participant
		sessions maintenance claims rooms inbox remote link dashboard maintainer version install
		uninstall import upgrade mcp serve status peers peer-status send delivery ack cycle-status
		cycle-ready cycle-pickup cycle-orient whoami claude codex grok agy opencode deepseek`) {
		knownCommands[word] = true
	}
}

// notAgentRun are commands that the maintainer runs at a terminal, that a launch or a host hook
// runs, the preflight runner runs, or that only the maintainer's steps name. The guide and the skills name them,
// but an agent does not run them in its own work.
var notAgentRun = [][]string{
	{"install"}, {"uninstall"}, {"upgrade"}, {"import"}, {"setup"}, {"serve"}, {"mcp"},
	{"link"}, {"remote"}, {"dashboard"}, {"maintainer"}, {"recover"}, {"hook"},
	{"participant", "holder"}, {"sessions", "purge"}, {"context", "enable"},
	{"preflight"}, {"claude"}, {"codex"}, {"grok"}, {"agy"}, {"opencode"}, {"deepseek"},
}

// commandPathMarkers mark the command path of a tool: DeepSeek's form, for a family that has
// the Koinon tools, which need no approval in every family's rules.
var commandPathMarkers = []string{"--as ", "command path", "(CLI:", "CLI: "}

var mentionPattern = regexp.MustCompile(`\bkoinon((?: [a-z][a-z-]*){1,2})`)

type commandMention struct {
	words []string
	line  string // the line and the line before it, where a wrapped marker can be
}

// koinonMentions lists each koinon command that text names, with its line.
func koinonMentions(text string) []commandMention {
	var mentions []commandMention
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		context := line
		if i > 0 {
			context = lines[i-1] + "\n" + line
		}
		for _, match := range mentionPattern.FindAllStringSubmatch(line, -1) {
			words := strings.Fields(match[1])
			if knownCommands[words[0]] {
				mentions = append(mentions, commandMention{words, context})
			}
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
		// The opt-in review session adds these rules (PDR 003, Decision 4).
		for _, grant := range agyReviewTreeGrants {
			add(grant.command)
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

// statesApproval reports whether the family's guide states how the command is approved: a
// sentence that names the command and says "ask first", "asks first" or "without an approval
// prompt" (Codex's sandbox), or DeepSeek's
// statement that every command goes through the session's own approval flow.
func statesApproval(guide string, words []string) bool {
	if strings.Contains(guide, "Approve the commands above and koinon guide --agent deepseek in this session's command\napproval flow.") {
		return true
	}
	name := "koinon " + strings.Join(words, " ")
	for _, sentence := range regexp.MustCompile(`[.;]\s`).Split(strings.ReplaceAll(guide, "\n", " "), -1) {
		if strings.Contains(sentence, name) && regexp.MustCompile(`\basks? first\b|without an approval prompt`).MatchString(sentence) {
			return true
		}
	}
	return false
}

// unruledAgentCommands lists each koinon command that text tells a family's agent to run, that
// the family's installed rules do not allow and whose approval its guide does not state.
func unruledAgentCommands(t *testing.T, family, guide, text string) []string {
	t.Helper()
	installed := installedKoinonCommands(t, family)
	var unruled []string
	for _, mention := range koinonMentions(text) {
		if slices.ContainsFunc(notAgentRun, func(p []string) bool { return hasPrefixWords(mention.words, p) }) {
			continue
		}
		if family != "deepseek" && slices.ContainsFunc(commandPathMarkers, func(m string) bool { return strings.Contains(mention.line, m) }) {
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
		if statesApproval(guide, mention.words[:1]) || statesApproval(guide, mention.words) {
			continue
		}
		unruled = append(unruled, "koinon "+strings.Join(mention.words, " ")+" in: "+strings.TrimSpace(mention.line[strings.LastIndex(mention.line, "\n")+1:]))
	}
	return unruled
}

// The guide and the skills name only commands that the family's installed rules allow, or the
// guide says that the command asks first (#961, sprint 2026-12-06 Guide and rules agree).
func TestGuideAndSkillCommandsMatchInstalledRules(t *testing.T) {
	skills, err := filepath.Glob(filepath.Join("..", "..", "agents", "skills", "*", "SKILL.md"))
	if err != nil || len(skills) == 0 {
		t.Fatalf("no skills found: %v", err)
	}
	for _, family := range core.SupportedFamilies() {
		t.Run(family, func(t *testing.T) {
			var guide strings.Builder
			if err := Guide(family, &guide); err != nil {
				t.Fatal(err)
			}
			cycle := &strings.Builder{}
			if err := GuideSection(family, "managed-cycle", cycle); err != nil {
				t.Fatal(err)
			}
			texts := map[string]string{"guide": guide.String() + cycle.String()}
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

func TestUnruledAgentCommandControl(t *testing.T) {
	const guide = "### Recommended permissions\nkoinon sessions asks first.\n"
	if got := unruledAgentCommands(t, "claude", guide, "Run koinon peers --json.\nRun koinon sessions list.\n"); len(got) != 0 {
		t.Fatalf("allowed and asking commands reported: %v", got)
	}
	got := unruledAgentCommands(t, "claude", guide, "Run koinon delivery 12 to read the state.\n")
	if len(got) != 1 || !strings.HasPrefix(got[0], "koinon delivery") {
		t.Fatalf("an unlisted command was not reported: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", guide, "Run koinon monitor list --as FAMILY:ID.\n"); len(got) != 0 {
		t.Fatalf("a command path form was reported: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", guide, "Run koinon monitor list.\n"); len(got) != 1 {
		t.Fatalf("an unlisted Grok command was not reported: %v", got)
	}
	if got := unruledAgentCommands(t, "grok", guide, "Read the inbox (CLI:\n`koinon inbox --limit 5`).\n"); len(got) != 0 {
		t.Fatalf("a wrapped command path form was reported: %v", got)
	}
	const sandbox = "koinon guide runs in the sandbox without an approval prompt.\n"
	if got := unruledAgentCommands(t, "codex", sandbox, "Read koinon guide --agent codex.\n"); len(got) != 0 {
		t.Fatalf("a command that the guide says runs without a prompt was reported: %v", got)
	}
	if got := unruledAgentCommands(t, "codex", "", "Read koinon guide --agent codex.\n"); len(got) != 1 {
		t.Fatalf("a Codex command with no rule and no statement was not reported: %v", got)
	}
}

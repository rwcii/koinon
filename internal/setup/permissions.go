package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
)

// ClaudeCommands are the agent-facing koinon commands that the recommended Claude rules
// allow, each with and without its arguments (CLI-RULES-550 in PDR 003, Decision 4). install, uninstall,
// upgrade, serve, setup, maintainer, dashboard, the context changes, sessions and participant
// holder stay out. The cycle-status, cycle-ready and cycle-pickup commands are for DeepSeek only
// (cmd/koinon refuses them for another family), so they are not here (#961).
var ClaudeCommands = []string{"guide", "status", "context show", "peers", "peer-status", "inbox", "ack", "send",
	"decision", "work", "claim renew", "memory", "monitor",
	"room list", "room members", "room post", "room read", "library", "review-worktree"}

// claudeCleanupRules cover the Git commands used during review and cleanup.
var claudeCleanupRules = []string{
	"Bash(git worktree prune)",
	"Bash(git worktree list)",
	"Bash(git status --ignored --short)",
	"Bash(git diff --check)",
}

// openCodeBashAllows are the Bash permission keys for OpenCode.
var openCodeBashAllows = []string{
	"koinon guide --agent opencode",
	"koinon guide --agent opencode --section managed-cycle",
	"koinon guide --agent opencode --section *",
	"koinon review-worktree *",
	"koinon verdict exec *",
	"git worktree prune",
	"git worktree list",
	"git status --ignored --short",
	"git diff --check",
}

// The recommended server-wide permission rules of docs/PERMISSIONS.md for each family: the
// koinon server's tools and the commands that agents run.
var (
	ClaudePermissions = append(append(claudeBashRules("koinon"), claudeCleanupRules...), append([]string{claudeVerdictRule}, claudeCIRunRules...)...)
	AgyPermissions    = agyBasePermissions()
	// CodexPermissions is the key that setup sets in the [mcp_servers.koinon] table.
	CodexPermissions = []string{`default_tools_approval_mode = "approve"`}
	// OpenCodePermissions are members of the permission object: a key, or bash.KEY.
	OpenCodePermissions = openCodePermissionRules()
)

const openCodeToolPermission = `"koinon_*": "allow"`

func openCodeBashRule(command string) string {
	return fmt.Sprintf(`"bash": {%q: "allow"}`, command)
}

func openCodePermissionRules() []string {
	rules := []string{openCodeToolPermission}
	for _, command := range openCodeBashAllows {
		rules = append(rules, openCodeBashRule(command))
	}
	return rules
}

// claudeBashRules are the server rule and the Bash rules of ClaudeCommands for program.
func claudeBashRules(program string) []string {
	rules := []string{"mcp__koinon__*"}
	for _, command := range ClaudeCommands {
		rules = append(rules, "Bash("+program+" "+command+")", "Bash("+program+" "+command+" *)")
	}
	return rules
}

// claudePermissions are ClaudePermissions and the same Bash rules for binary, the absolute
// path that the installed Claude configuration runs, which agents also call; a path that the
// shell must quote is quoted as setup quotes it in commands.
func claudePermissions(binary string) []string {
	rules := slices.Clone(ClaudePermissions)
	if binary != "" && binary != "koinon" {
		word := ShellWord(binary)
		rules = append(rules, claudeBashRules(word)[1:]...)
		rules = append(rules, "Bash("+word+" verdict exec:*)")
	}
	return rules
}

func grokLaunch(checks AgyCheckFacts) string {
	parts := []string{"koinon grok --allow 'MCPTool(koinon__*)'"}
	for _, rule := range checks.grokRules() {
		parts = append(parts, "--allow '"+rule+"'")
	}
	return strings.Join(parts, " ")
}

// PermissionsResult reports one family's recommended permission rules in its settings file.
type PermissionsResult struct {
	Family       string `json:"family"`
	SettingsFile string `json:"settings_file,omitempty"`
	// AdditionalSettingsFile is the Codex command rules file when both files need a rule.
	AdditionalSettingsFile string `json:"additional_settings_file,omitempty"`
	// CommandRuleNote names a Codex command rules file that could not be read or written.
	CommandRuleNote string `json:"command_rule_note,omitempty"`
	// Outcome is present, missing, added, different, unreadable or manual.
	Outcome string   `json:"outcome"`
	Missing []string `json:"missing,omitempty"`
	Added   []string `json:"added,omitempty"`
	// Different lists rules whose key the file sets to another value; they are never changed.
	Different          []string `json:"different,omitempty"`
	Reason             string   `json:"reason,omitempty"`
	Note               string   `json:"note,omitempty"`
	ProjectCheckSource string   `json:"project_check_source,omitempty"`
	ProjectCheckNote   string   `json:"project_check_note,omitempty"`
}

const missingNote = "Run koinon install in a terminal to add them, or merge them by hand (docs/PERMISSIONS.md)."

// AddedSettingsFiles lists the settings files to which permission rules were added.
func (r PermissionsResult) AddedSettingsFiles() []string {
	if len(r.Added) == 0 {
		return nil
	}
	if r.AdditionalSettingsFile != "" && slices.ContainsFunc(r.Added, func(rule string) bool {
		return strings.HasPrefix(rule, "prefix_rule(") || strings.HasPrefix(rule, "remove legacy prefix_rule(")
	}) {
		if r.Outcome == "different" {
			return []string{r.AdditionalSettingsFile}
		}
		return []string{r.SettingsFile, r.AdditionalSettingsFile}
	}
	return []string{r.SettingsFile}
}

const claudeVerdictRule = "Bash(koinon verdict exec:*)"
const agyVerdictRule = `command(regex:^koinon\x20verdict\x20exec\x20--reference\x20[A-Za-z0-9-]{1,32}\x20--(\x20[A-Za-z0-9_./:=-]+)+$)`

// claudeCIRunRules are the CI run read/rerun rules offered for Claude (#876).
var claudeCIRunRules = []string{"Bash(gh run rerun:*)", "Bash(gh run view:*)"}

// codexVerdictRule is the single native command rule from PDR 005 Decision 3 (#852).
const codexVerdictRule = `prefix_rule(pattern=["koinon", "verdict", "exec"], decision="allow")`

// codexCIRunRuleEntries are the CI run read/rerun prefix rules offered for Codex (#876).
var codexCIRunRuleEntries = []codexCommandRule{
	codexPrefixRule([]string{"gh", "run", "rerun"}),
	codexPrefixRule([]string{"gh", "run", "view"}),
}

// codexCleanupRuleEntries are the Codex command rules for guide, review and cleanup.
var codexCleanupRuleEntries = []codexCommandRule{
	codexPrefixRule([]string{"koinon", "guide", "--agent", "codex"}),
	codexPrefixRule([]string{"koinon", "review-worktree", "add"}),
	codexPrefixRule([]string{"koinon", "review-worktree", "clean"}),
	codexPrefixRule([]string{"koinon", "review-worktree", "remove"}),
	codexPrefixRule([]string{"koinon", "review-worktree", "delete-branch"}),
	codexPrefixRule([]string{"git", "worktree", "prune"}),
	codexPrefixRule([]string{"git", "worktree", "list"}),
	codexPrefixRule([]string{"git", "status", "--ignored", "--short"}),
}

var codexCleanupRules = func() []string {
	rules := make([]string, len(codexCleanupRuleEntries))
	for i, entry := range codexCleanupRuleEntries {
		rules[i] = entry.rule
	}
	return rules
}()

func codexAllowPrefixMatches(raw []byte, tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	var b strings.Builder
	b.WriteString(`(?m)^[ \t]*prefix_rule\s*\(\s*pattern\s*=\s*\[\s*`)
	writeToken := func(token string) {
		q := regexp.QuoteMeta(token)
		b.WriteString(`(?:"` + q + `"|'` + q + `')\s*`)
	}
	writeToken(tokens[0])
	for _, token := range tokens[1:] {
		b.WriteString(`(?:,\s*`)
		writeToken(token)
	}
	for range tokens[1:] {
		b.WriteString(`)?`)
	}
	b.WriteString(`,?\s*\]\s*,\s*decision\s*=\s*(?:"allow"|'allow')\s*,?\s*\)[ \t\r]*(?:#.*)?$`)
	return regexp.MustCompile(b.String()).Match(raw)
}

// Permissions reports the family's recommended rules that its settings file lacks. With add,
// it adds them and keeps every other setting; without add, it changes nothing. A file that
// is unsafe or not in the expected form is reported, and add refuses it.
func Permissions(o Options, add bool) (PermissionsResult, error) {
	result := PermissionsResult{Family: o.Family}
	var err error
	switch o.Family {
	case "claude":
		dir := o.ClaudeConfig
		if dir == "" {
			dir = claudeConfigDir(os.Getenv)
		}
		binary := o.Binary
		if binary == "" {
			binary, _ = defaultBinary()
		}
		result.ProjectCheckSource, result.ProjectCheckNote = o.AgyChecks.Source, o.AgyChecks.Note
		projectRules := o.AgyChecks.claudeRules()
		rules := append(claudePermissions(binary), projectRules...)
		err = allowList(&result, statusLine{settings: filepath.Join(dir, "settings.json")}, rules, func(rule string) []string {
			if rule == "mcp__koinon__*" {
				return []string{"mcp__koinon"}
			}
			if slices.Contains(projectRules, rule) || slices.Contains(claudeCleanupRules, rule) {
				cmd := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
				fields := strings.Fields(cmd)
				var covering []string
				if len(fields) >= 1 {
					covering = append(covering, "Bash("+fields[0]+" *)", "Bash("+fields[0]+":*)")
				}
				if len(fields) >= 2 {
					prefix := fields[0] + " " + fields[1]
					covering = append(covering, "Bash("+prefix+" *)", "Bash("+prefix+":*)")
				}
				return covering
			}
			if slices.Contains(claudeCIRunRules, rule) {
				cmd := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ":*)")
				return []string{"Bash(gh *)", "Bash(gh:*)", "Bash(gh run *)", "Bash(gh run:*)", "Bash(" + cmd + " *)"}
			}
			program := "koinon"
			if word := ShellWord(binary); strings.HasPrefix(rule, "Bash("+word+" ") {
				program = word
			}
			return []string{"Bash(" + program + " *)", "Bash(" + program + ":*)"}
		}, add)
	case "agy":
		result.ProjectCheckSource, result.ProjectCheckNote = o.AgyChecks.Source, o.AgyChecks.agyNote()
		err = allowList(&result, statusLine{settings: agySettingsFile(o), label: "Antigravity settings"}, agyPermissions(o.AgyChecks), agyCoveringRules, add)
	case "codex":
		var root string
		if root, err = codexHome(o); err == nil {
			err = codexPermissions(&result, root, o.AgyChecks, add, o.codexConfigOnly)
		}
	case "opencode":
		var root string
		result.ProjectCheckSource, result.ProjectCheckNote = o.AgyChecks.Source, o.AgyChecks.Note
		if root, err = openCodeRoot(o); err == nil {
			err = openCodePermission(&result, root, o.AgyChecks, add)
		}
	case "grok":
		result.ProjectCheckSource, result.ProjectCheckNote = o.AgyChecks.Source, o.AgyChecks.Note
		err = grokPermissions(&result, grokConfigFile(o), o.AgyChecks, add)
	case "deepseek":
		result.Outcome, result.Note = "manual", "Approve the exact commands of koinon guide --agent deepseek, including koinon guide --agent deepseek --section NAME for each section NAME, in the session's own approval flow."
	default:
		return result, errors.New("unknown agent family")
	}
	if err != nil {
		if add {
			return result, err
		}
		var refused SettingsError
		result.Outcome, result.Reason = "unreadable", err.Error()
		if errors.As(err, &refused) {
			result.Reason = refused.Code
		}
		result.Missing = nil
		return result, nil
	}
	if result.Outcome == "missing" {
		result.Note = missingNote
	}
	return result, nil
}

// conclude sets the outcome after the missing and different rules are known, or, with add
// and no different rule, writes the missing rules through write and records them as added.
func conclude(result *PermissionsResult, add bool, write func() error) error {
	switch {
	case len(result.Different) > 0:
		// A rule the person set otherwise: the file is left as it is (#449).
		result.Outcome = "different"
		return nil
	case len(result.Missing) == 0:
		result.Outcome = "present"
		return nil
	case !add:
		result.Outcome = "missing"
		return nil
	}
	if err := write(); err != nil {
		return err
	}
	result.Outcome, result.Added, result.Missing = "added", result.Missing, nil
	return nil
}

// allowList handles a JSON settings file whose permissions.allow is a list of rules, as
// Claude Code and Antigravity keep them. covers names broader rules that also cover a rule.
func allowList(result *PermissionsResult, l statusLine, rules []string, covers func(string) []string, add bool) error {
	result.SettingsFile = l.settings
	raw, fields, err := l.read()
	if err != nil {
		return err
	}
	var allow []string
	var items []json.RawMessage // the existing rules, kept as written
	var permissions []field
	if value := lookup(fields, "permissions"); value != nil {
		if permissions, err = objectFields(value); err == nil {
			if list := lookup(permissions, "allow"); list != nil {
				err = json.Unmarshal(list, &items)
			}
			// Every rule must be a string; a null would decode as "" and be rewritten.
			for _, item := range items {
				var rule string
				if err != nil || !bytes.HasPrefix(bytes.TrimSpace(item), []byte(`"`)) || json.Unmarshal(item, &rule) != nil {
					err = errors.New("not a rule")
					break
				}
				allow = append(allow, rule)
			}
		}
		if err != nil {
			return SettingsError{"settings_invalid", "permissions.allow in the " + l.name() + " file is not a list of rules; not changed", l.settings}
		}
	}
	for _, rule := range rules {
		if !slices.Contains(allow, rule) && !slices.ContainsFunc(covers(rule), func(r string) bool { return slices.Contains(allow, r) }) {
			result.Missing = append(result.Missing, rule)
		}
	}
	return conclude(result, add, func() error {
		for _, rule := range result.Missing {
			item, err := json.Marshal(rule)
			if err != nil {
				return err
			}
			items = append(items, item)
		}
		list, err := json.Marshal(items)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(l.settings), 0700); err != nil {
			return err
		}
		return l.write(raw, replace(fields, "permissions", encodeFields(replace(permissions, "allow", list))))
	})
}

// codexApproval sets default_tools_approval_mode in the [mcp_servers.koinon] table that
// codex mcp add wrote, by inserting one line at the end of that table; every other line is
// kept as written. The file is parsed before and after: the result must parse and differ only
// in that key.
func codexApproval(result *PermissionsResult, path string, add bool) error {
	l := statusLine{settings: path, label: "Codex configuration"}
	result.SettingsFile = path
	raw, err := l.readRaw()
	if err != nil {
		return err
	}
	before, err := codexServer(raw)
	if err != nil {
		return SettingsError{"settings_invalid", "the Codex configuration is not valid TOML; not changed", path}
	}
	if before == nil {
		return SettingsError{"settings_no_server", "the Codex configuration has no mcp_servers.koinon entry; run setup first", path}
	}
	switch value := before["default_tools_approval_mode"]; value {
	case "approve":
	case nil:
		result.Missing = CodexPermissions
	default:
		result.Different = []string{fmt.Sprintf("default_tools_approval_mode = %q", fmt.Sprint(value))}
	}
	return conclude(result, add, func() error {
		unusual := SettingsError{"settings_unusual", "the Codex configuration does not keep mcp_servers.koinon as a [mcp_servers.koinon] table; not changed", path}
		lines := strings.SplitAfter(string(raw), "\n")
		start, end := -1, len(lines)
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "[") {
				continue
			}
			if start >= 0 && end == len(lines) {
				end = i
			}
			header, _, _ := strings.Cut(strings.TrimPrefix(trimmed, "["), "]")
			if !strings.HasPrefix(trimmed, "[[") && plainKey(header) == "mcp_servers.koinon" {
				start = i
			}
		}
		if start < 0 {
			return unusual
		}
		at := start + 1
		for i := start + 1; i < end; i++ {
			if trimmed := strings.TrimSpace(lines[i]); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				at = i + 1
			}
		}
		if !strings.HasSuffix(lines[at-1], "\n") {
			lines[at-1] += "\n"
		}
		lines = slices.Insert(lines, at, CodexPermissions[0]+"\n")
		data := []byte(strings.Join(lines, ""))
		after, err := codexServer(data)
		if err != nil || after == nil || after["default_tools_approval_mode"] != "approve" {
			return unusual
		}
		delete(after, "default_tools_approval_mode")
		if !reflect.DeepEqual(after, before) {
			return unusual
		}
		return l.writeRaw(raw, data)
	})
}

// codexProjectCheckRuleEntries builds the Codex prefix rules for a project's check facts:
// go test and go vet run through koinon check-run (#903), while gofmt -l . keeps the approved
// direct prefix rule (#896, PDR 003 Decision 4).
func codexProjectCheckRuleEntries(checks AgyCheckFacts) []codexCommandRule {
	var entries []codexCommandRule
	for _, command := range checks.commands {
		if command == "gofmt -l ." {
			entries = append(entries, codexPrefixRule(strings.Fields(command)))
			continue
		}
		tokens := append([]string{"koinon", "check-run"}, strings.Fields(command)...)
		entries = append(entries, codexPrefixRule(tokens))
	}
	return entries
}

// ExactProjectCheckArgs validates that args match one of the four built-in exact project
// check forms with no extra flags or trailing arguments, and that any -timeout value is a
// positive Go duration (#903).
func ExactProjectCheckArgs(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	for _, arg := range args {
		if arg == "" || strings.ContainsAny(arg, " \t\r\n") {
			return "", false
		}
	}
	joined := strings.Join(args, " ")
	matched := false
	for _, pattern := range exactProjectCheckPatterns {
		if pattern.MatchString(joined) {
			matched = true
			break
		}
	}
	if !matched {
		return "", false
	}
	if len(args) == 6 && args[0] == "go" && args[1] == "test" && args[2] == "-race" && args[3] == "-timeout" {
		d, err := time.ParseDuration(args[4])
		if err != nil || d <= 0 {
			return "", false
		}
	}
	return joined, true
}

// ProjectCheckConfigured reports whether exact is listed in Required checks of the current
// Git worktree's .koinon/skills/check.md (#903).
func ProjectCheckConfigured(ctx context.Context, dir, exact string) (bool, string) {
	facts := ReadProjectCheckFacts(ctx, dir)
	if slices.Contains(facts.commands, exact) {
		return true, ""
	}
	return false, facts.Note
}

// ReadProjectCheckFacts reads .koinon/skills/check.md for the Git worktree containing dir.
func ReadProjectCheckFacts(ctx context.Context, dir string) AgyCheckFacts {
	cmd := exec.CommandContext(ctx, platform.GitExecutable(), "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	cmd.Env = append(core.CleanGitEnvironment(), "LC_ALL=C")
	cmd.WaitDelay = 100 * time.Millisecond
	output, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && (strings.Contains(string(exit.Stderr), "not a git repository") ||
		strings.Contains(string(exit.Stderr), "must be run in a work tree") ||
		strings.Contains(string(exit.Stderr), "xcode-select: note: No developer tools were found")):
		return AgyCheckFacts{Note: "Not inside a Git worktree; no .koinon/skills/check.md found."}
	case err != nil:
		return AgyCheckFacts{Note: "Git could not identify a worktree."}
	}
	root := strings.TrimSuffix(string(output), "\n")
	if !filepath.IsAbs(root) {
		return AgyCheckFacts{Note: "Git did not return an absolute worktree path."}
	}
	return agyCheckFactsWithRoot(root, "")
}

func codexPermissions(result *PermissionsResult, root string, checks AgyCheckFacts, add, configOnly bool) error {
	configFile := filepath.Join(root, "config.toml")
	if configOnly {
		return codexApproval(result, configFile, add)
	}
	result.ProjectCheckSource, result.ProjectCheckNote = checks.Source, checks.Note
	rules := statusLine{settings: filepath.Join(root, "rules", "koinon.rules"), label: "Codex command rules"}
	if err := codexApproval(result, configFile, false); err != nil {
		return err
	}
	raw, err := rules.readRaw()
	if err != nil {
		result.CommandRuleNote = fmt.Sprintf("%s: %v", rules.settings, err)
		if add && result.Outcome == "missing" {
			return codexApproval(result, configFile, true)
		}
		return nil
	}
	entries := append([]codexCommandRule{codexPrefixRule([]string{"koinon", "verdict", "exec"})}, codexCIRunRuleEntries...)
	entries = append(entries, codexCleanupRuleEntries...)
	entries = append(entries, codexProjectCheckRuleEntries(checks)...)
	var missingRules []string
	for _, entry := range entries {
		if !codexAllowPrefixMatches(raw, entry.tokens) {
			missingRules = append(missingRules, entry.rule)
		}
	}
	if len(missingRules) == 0 {
		if add && result.Outcome == "missing" {
			result.Missing = nil
			return codexApproval(result, configFile, true)
		}
		return nil
	}
	if result.Outcome == "missing" {
		if add {
			result.Missing = nil
			if err := codexApproval(result, configFile, true); err != nil {
				return err
			}
		}
	}
	if result.Outcome == "different" || result.Outcome == "missing" || len(result.Added) != 0 {
		result.AdditionalSettingsFile = rules.settings
	} else {
		result.SettingsFile = rules.settings
	}
	if !add {
		result.Missing = append(slices.Clone(result.Missing), missingRules...)
		if result.Outcome != "different" {
			result.Outcome = "missing"
		}
		return nil
	}
	var data bytes.Buffer
	data.Write(raw)
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		data.WriteByte('\n')
	}
	for _, rule := range missingRules {
		fmt.Fprintln(&data, rule)
	}
	write := os.MkdirAll(filepath.Dir(rules.settings), 0700)
	if write == nil {
		write = rules.writeRaw(raw, data.Bytes())
	}
	if write != nil {
		result.CommandRuleNote = fmt.Sprintf("%s: %v", rules.settings, write)
		if result.Outcome == "different" {
			return nil
		}
		return write
	}
	result.Added = append(slices.Clone(result.Added), missingRules...)
	if result.Outcome != "different" {
		result.Outcome = "added"
	}
	return nil
}

// codexServer parses a Codex configuration and returns its mcp_servers.koinon table, or nil.
func codexServer(raw []byte) (map[string]any, error) {
	var config map[string]any
	if _, err := toml.Decode(string(raw), &config); err != nil {
		return nil, err
	}
	servers, _ := config["mcp_servers"].(map[string]any)
	server, _ := servers["koinon"].(map[string]any)
	return server, nil
}

// plainKey removes the quotes and spaces of a TOML key.
func plainKey(key string) string {
	return strings.NewReplacer(" ", "", "\t", "", `"`, "", "'", "").Replace(key)
}

// openCodePermission adds "koinon_*": "allow" and the guide command's bash rule to the
// permission object of opencode.json. OpenCode applies the last matching rule, so the rules
// are appended. A permission or bash value that is a single action is kept: "allow" covers
// the rule, another action is reported as different and nothing is added.
func openCodeWildcardMatches(pattern, command string) bool {
	if strings.HasSuffix(pattern, " *") && command == strings.TrimSuffix(pattern, " *") {
		return true
	}
	p, s := 0, 0
	starIdx, matchIdx := -1, 0
	for s < len(command) {
		switch {
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == command[s]):
			p++
			s++
		case p < len(pattern) && pattern[p] == '*':
			starIdx = p
			matchIdx = s
			p++
		case starIdx != -1:
			p = starIdx + 1
			matchIdx++
			s = matchIdx
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

func openCodeBashCommands(checks AgyCheckFacts) []string {
	commands := slices.Clone(openCodeBashAllows)
	for _, cmd := range checks.commands {
		if !slices.Contains(commands, cmd) {
			commands = append(commands, cmd)
		}
	}
	return commands
}

func openCodePermission(result *PermissionsResult, root string, checks AgyCheckFacts, add bool) error {
	l := statusLine{settings: filepath.Join(root, "opencode.json"), label: "OpenCode configuration"}
	result.SettingsFile = l.settings
	if _, err := os.Lstat(filepath.Join(root, "opencode.jsonc")); err == nil {
		result.SettingsFile = filepath.Join(root, "opencode.jsonc")
		return SettingsError{"settings_jsonc", "OpenCode uses opencode.jsonc; merge the rules by hand", result.SettingsFile}
	}
	raw, fields, err := l.read()
	if err != nil {
		return err
	}
	invalid := SettingsError{"settings_invalid", "permission in the OpenCode configuration is not an object of actions; not changed", l.settings}
	action := func(value json.RawMessage) (string, bool) {
		var s string
		return s, value != nil && json.Unmarshal(value, &s) == nil
	}
	permission := lookup(fields, "permission")
	var members, bash []field
	if permission != nil {
		if s, ok := action(permission); ok {
			if s != "allow" {
				result.Different = []string{`"permission": "` + s + `"`}
			}
			return conclude(result, add, nil)
		}
		if members, err = objectFields(permission); err != nil {
			return invalid
		}
	}
	switch s, ok := action(lookup(members, "koinon_*")); {
	case !ok && lookup(members, "koinon_*") != nil:
		return invalid
	case !ok:
		result.Missing = append(result.Missing, openCodeToolPermission)
	case s != "allow":
		result.Different = append(result.Different, `"koinon_*": "`+s+`"`)
	}
	bashValue := lookup(members, "bash")
	var missingBash []string
	if s, ok := action(bashValue); ok {
		if s != "allow" {
			result.Different = append(result.Different, `"bash": "`+s+`"`)
		}
	} else {
		if bashValue != nil {
			bash, err = objectFields(bashValue)
		}
		if err != nil {
			return invalid
		}
		for _, command := range openCodeBashCommands(checks) {
			idx := slices.IndexFunc(bash, func(f field) bool { return f.key == command })
			if idx < 0 {
				missingBash = append(missingBash, command)
				result.Missing = append(result.Missing, openCodeBashRule(command))
				continue
			}
			s, ok := action(bash[idx].value)
			if !ok {
				return invalid
			}
			// OpenCode applies the last matching rule, so inspect the final matching entry
			// regardless of the exact key's action.
			finalKey, finalAction := command, s
			for j := idx + 1; j < len(bash); j++ {
				if openCodeWildcardMatches(bash[j].key, command) {
					later, ok := action(bash[j].value)
					if !ok {
						return invalid
					}
					finalKey, finalAction = bash[j].key, later
				}
			}
			if finalAction != "allow" {
				if finalKey == command {
					result.Different = append(result.Different, fmt.Sprintf(`"bash": {%q: %q}`, command, finalAction))
				} else {
					result.Different = append(result.Different, fmt.Sprintf(`"bash": {%q: %q} (shadows %q)`, finalKey, finalAction, command))
				}
			}
		}
	}
	return conclude(result, add, func() error {
		if lookup(members, "koinon_*") == nil {
			members = replace(members, "koinon_*", json.RawMessage(`"allow"`))
		}
		for _, command := range missingBash {
			bash = replace(bash, command, json.RawMessage(`"allow"`))
		}
		if len(missingBash) > 0 {
			members = replace(members, "bash", encodeFields(bash))
		}
		if err := os.MkdirAll(root, 0700); err != nil {
			return err
		}
		return l.write(raw, replace(fields, "permission", encodeFields(members)))
	})
}

// Inspection is one family's state on this machine, read without a change.
type Inspection struct {
	Family      string             `json:"family"`
	CLI         string             `json:"cli,omitempty"`
	Configured  bool               `json:"configured"`
	Permissions *PermissionsResult `json:"permissions,omitempty"`
	// StatusLine is the state of a configured claude, agy or grok family's status line for an
	// install that does not set the family up: current, needed, declined, changed or skipped
	// (#631). It is empty when the state is not known; StatusLineError then says why.
	StatusLine      string `json:"status_line,omitempty"`
	StatusLineError string `json:"status_line_error,omitempty"`
	// QuestionHookNeeded means setup would add or update the family's PreToolUse group.
	QuestionHookNeeded bool   `json:"question_hook_needed,omitempty"`
	QuestionHookError  string `json:"question_hook_error,omitempty"`
	// Error is set when the CLI's own read failed, so Configured is not known (#551).
	Error string `json:"error,omitempty"`
	// Survey is the feedback survey opt-out state for a configured family.
	Survey      string `json:"survey,omitempty"`
	SurveyError string `json:"survey_error,omitempty"`
}

// absent reports whether a failed read of the koinon server says that there is none: Claude
// Code and Codex answer a get of a missing server with an error.
func absent(family, output string) bool {
	switch family {
	case "claude", "codex":
		return strings.Contains(ansi.ReplaceAllString(output, ""), "No MCP server named")
	}
	return false
}

// Inspect finds the family's CLI on PATH (or o.CLI), whether its koinon server runs exactly
// o.Binary, and its permission rules. It changes nothing.
func Inspect(ctx context.Context, o Options) Inspection {
	in := Inspection{Family: o.Family}
	cli := o.CLI
	if cli == "" {
		cli, _ = exec.LookPath(o.Family)
	}
	if cli == "" || !filepath.IsAbs(cli) {
		return in
	}
	in.CLI = cli
	// Only a completed answer counts: "No MCP server named" with a nonzero exit means that
	// the server is not there; output that did not end, or a stopped CLI, is not read.
	var exit *exec.ExitError
	if o.Family == "opencode" {
		// OpenCode's configuration files are read; its list may not show the command (#692).
		if ok, err := serverConfigured(ctx, o, cli); err != nil {
			in.Error = err.Error()
		} else {
			in.Configured = ok
		}
	} else {
		switch out, err := readCLI(ctx, 250*time.Millisecond, cli, getCommand(o.Family)...); {
		case err == nil:
			in.Configured = configured(o.Family, out, o.Binary)
		case !errors.As(err, &exit) || ctx.Err() != nil || !absent(o.Family, out):
			in.Error = fmt.Sprintf("%s %s: %v", cli, strings.Join(getCommand(o.Family), " "), err)
		}
	}
	if result, err := Permissions(o, false); err == nil {
		in.Permissions = &result
	}
	if in.Configured {
		if needed, err := questionHookNeeded(o); err != nil {
			in.QuestionHookError = err.Error()
		} else {
			in.QuestionHookNeeded = needed
		}
	}
	if in.Configured && statusLineFamilies[o.Family] {
		if state, err := StatusLineState(o); err != nil {
			in.StatusLineError = err.Error()
		} else {
			in.StatusLine = state
		}
	}
	if in.Configured && surveyOptOutFamilies[o.Family] {
		skipAgySurvey := false
		if o.Family == "agy" {
			if info, err := os.Stat(filepath.Dir(agySettingsFile(o))); err != nil || !info.IsDir() {
				skipAgySurvey = true
			}
		}
		if !skipAgySurvey {
			finding := surveyFinding(o)
			switch finding.State {
			case SurveyError:
				in.SurveyError = finding.Detail
			case SurveyNoOptOut:
			default:
				in.Survey = finding.State
			}
		}
	}
	return in
}

// Offer shows rules that can be added on tell and adds them when the person accepts at ask.
// permissions is Permissions, or a test's stand-in.
func Offer(o Options, permissions func(Options, bool) (PermissionsResult, error), ask func(string) (bool, error), tell io.Writer) (PermissionsResult, error) {
	result, err := permissions(o, false)
	if err != nil {
		return result, err
	}
	if result.ProjectCheckNote != "" {
		fmt.Fprintf(tell, "%s: %s\n", o.Family, result.ProjectCheckNote)
	}
	commandRuleNote := result.CommandRuleNote
	if commandRuleNote != "" {
		fmt.Fprintf(tell, "%s: command rule skipped: %s\n", o.Family, commandRuleNote)
	}
	switch result.Outcome {
	case "missing", "different":
		files := result.SettingsFile
		if result.Outcome == "different" {
			fmt.Fprintf(tell, "%s: kept your setting %s in %s\n", o.Family, strings.Join(result.Different, ", "), result.SettingsFile)
			if result.AdditionalSettingsFile == "" || len(result.Missing) == 0 {
				return result, nil
			}
			files = result.AdditionalSettingsFile
		} else if result.AdditionalSettingsFile != "" {
			files += " and " + result.AdditionalSettingsFile
		}
		showMissingPermissions(tell, o, result.Missing)
		yes, err := ask("Add them to " + files + "?")
		if err != nil || !yes {
			return result, err
		}
		o.codexConfigOnly = commandRuleNote != ""
		if result, err = permissions(o, true); err != nil {
			var refused SettingsError
			result.Reason = err.Error()
			if errors.As(err, &refused) {
				result.Reason = refused.Code
			}
			if len(result.Added) > 0 {
				result.Outcome = "added"
				fmt.Fprintf(tell, "%s: added %d rule(s), then could not add remaining rules: %v\n", o.Family, len(result.Added), err)
			} else {
				result.Outcome = "unreadable"
				fmt.Fprintf(tell, "%s: not changed: %v\n", o.Family, err)
			}
		} else if result.CommandRuleNote != "" {
			fmt.Fprintf(tell, "%s: command rule skipped: %s\n", o.Family, result.CommandRuleNote)
		}
		if o.codexConfigOnly {
			result.CommandRuleNote = commandRuleNote
		}
	case "manual":
		fmt.Fprintf(tell, "%s: %s\n", o.Family, result.Note)
	case "unreadable":
		fmt.Fprintf(tell, "%s: permission rules not read (%s): %s\n", o.Family, result.Reason, result.SettingsFile)
	}
	return result, nil
}

func showMissingPermissions(tell io.Writer, o Options, missing []string) {
	var project []string
	switch o.Family {
	case "agy":
		project = o.AgyChecks.rules()
	case "claude":
		project = o.AgyChecks.claudeRules()
	case "codex":
		project = o.AgyChecks.codexRules()
	case "grok":
		project = o.AgyChecks.grokRules()
	case "opencode":
		for _, cmd := range o.AgyChecks.commands {
			project = append(project, openCodeBashRule(cmd))
		}
	}
	var sharedMissing, projectMissing []string
	for _, rule := range missing {
		if slices.Contains(project, rule) {
			projectMissing = append(projectMissing, rule)
		} else {
			sharedMissing = append(sharedMissing, rule)
		}
	}
	if o.Family != "agy" {
		if len(sharedMissing) > 0 {
			if o.Family == "grok" {
				fmt.Fprintf(tell, "grok: these permission rules apply in all workspaces (Grok's * globs can match flags such as -c/--output/difftool and WebFetch can send URL parameters; see docs/PERMISSIONS.md):\n")
			} else {
				fmt.Fprintf(tell, "%s: these permission rules let its sessions use Koinon without a prompt for each call:\n", o.Family)
			}
			for _, rule := range sharedMissing {
				fmt.Fprintln(tell, "  "+rule)
			}
		}
		if len(projectMissing) > 0 {
			fmt.Fprintf(tell, "%s: project check rules selected by %q. These grants apply in all workspaces:\n", o.Family, o.AgyChecks.Source)
			for _, rule := range projectMissing {
				fmt.Fprintln(tell, "  "+rule)
			}
		}
		return
	}
	if len(sharedMissing) > 0 {
		fmt.Fprintln(tell, "agy: shared Koinon and Git check rules to add to your user settings. These grants apply in all workspaces:")
		for _, rule := range sharedMissing {
			fmt.Fprintln(tell, "  "+rule)
		}
	}
	if len(projectMissing) > 0 {
		fmt.Fprintf(tell, "agy: project check rules selected by %q. These grants apply in all workspaces:\n", o.AgyChecks.Source)
		for _, rule := range projectMissing {
			fmt.Fprintln(tell, "  "+rule)
		}
	}
}

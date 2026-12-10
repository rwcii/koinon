package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
)

func TestSetupPreservesExistingPermissionSettings(t *testing.T) {
	for _, family := range []string{"claude", "codex", "agy", "opencode"} {
		t.Run(family, func(t *testing.T) {
			dir := t.TempDir()
			cli, _, _ := syntheticCLI(t, family)
			o := Options{Family: family, CLI: cli, Binary: "/opt/koinon/bin/koinon",
				StateDir: filepath.Join(dir, "state"), ClaudeConfig: filepath.Join(dir, "claude"),
				CodexHome: filepath.Join(dir, "codex"), AgyRoot: filepath.Join(dir, "agy"),
				Opencode: xdgOpenCode(t, dir)}
			var file, field string
			var before []byte
			switch family {
			case "claude":
				file, field = filepath.Join(o.ClaudeConfig, "settings.json"), "permissions"
				before = []byte(`{"permissions":{"allow":["mcp__other__read"],"deny":["Bash(sudo *)"]},"theme":"dark"}`)
			case "codex":
				file = filepath.Join(o.CodexHome, "config.toml")
				before = []byte("[mcp_servers.other]\ncommand = \"other\"\ndefault_tools_approval_mode = \"prompt\"\n")
			case "agy":
				// CLI permissions live separately from the customization/hook root, beside the
				// status line that setup adds (#512).
				file, field = filepath.Join(dir, "antigravity-cli", "settings.json"), "permissions"
				before = []byte(`{"permissions":{"allow":["mcp(other/read)"],"deny":["command(sudo)"]}}`)
			case "opencode":
				file, field = filepath.Join(o.Opencode, "opencode.json"), "permission"
				before = []byte(`{"permission":{"other_read":"ask","bash":{"sudo *":"deny"}},"mcp":{}}`)
			}
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, before, 0600); err != nil {
				t.Fatal(err)
			}
			for pass := 0; pass < 2; pass++ {
				if _, err := Run(context.Background(), o); err != nil {
					t.Fatal(err)
				}
				after, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				if field == "" {
					if !bytes.Equal(before, after) {
						t.Fatal("setup rewrote native permission configuration")
					}
					continue
				}
				var original, current map[string]json.RawMessage
				if json.Unmarshal(before, &original) != nil || json.Unmarshal(after, &current) != nil {
					t.Fatal("setup damaged native configuration")
				}
				var want, got any
				if json.Unmarshal(original[field], &want) != nil || json.Unmarshal(current[field], &got) != nil {
					t.Fatal("setup removed permission settings")
				}
				wantJSON, _ := json.Marshal(want)
				gotJSON, _ := json.Marshal(got)
				if !bytes.Equal(wantJSON, gotJSON) {
					t.Fatal("setup changed native permission settings")
				}
			}
		})
	}
}

func TestClaudePermissionRules(t *testing.T) {
	read := func(t *testing.T, path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	t.Run("absent file", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "claude")
		result, err := claudeRules(dir, false)
		if err != nil || result.Outcome != "missing" || len(result.Missing) != len(claudeWant) || result.Note != missingNote {
			t.Fatalf("check: %+v %v", result, err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("the check created the configuration directory")
		}
		if result, err = claudeRules(dir, true); err != nil || result.Outcome != "added" || len(result.Added) != len(claudeWant) {
			t.Fatalf("add: %+v %v", result, err)
		}
		info, err := os.Stat(result.SettingsFile)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("settings file: %v %v", info, err)
		}
		var got struct{ Permissions struct{ Allow []string } }
		if json.Unmarshal(read(t, result.SettingsFile), &got) != nil || !slices.Equal(got.Permissions.Allow, claudeWant) {
			t.Fatalf("allow: %v", got.Permissions.Allow)
		}
	})
	t.Run("merge keeps other settings", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		before := `{"theme":"dark","permissions":{"deny":["Bash(sudo *)"],"allow":["mcp__other__read","Bash(koinon status)","Read(\u002ftmp)"],"defaultMode":"auto"},"statusLine":{"type":"command","command":"x"}}`
		if err := os.WriteFile(path, []byte(before), 0640); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0640); err != nil {
			t.Fatal(err)
		}
		result, err := claudeRules(dir, false)
		if err != nil || result.Outcome != "missing" || slices.Contains(result.Missing, "Bash(koinon status)") || len(result.Missing) != len(claudeWant)-1 {
			t.Fatalf("check: %+v %v", result, err)
		}
		if string(read(t, path)) != before {
			t.Fatal("the check changed the settings")
		}
		if result, err = claudeRules(dir, true); err != nil || result.Outcome != "added" || len(result.Added) != len(claudeWant)-1 || result.Missing != nil {
			t.Fatalf("add: %+v %v", result, err)
		}
		var got map[string]any
		if json.Unmarshal(read(t, path), &got) != nil {
			t.Fatal("invalid settings after add")
		}
		allow := []any{"mcp__other__read", "Bash(koinon status)", "Read(/tmp)"}
		for _, rule := range claudeWant {
			if rule != "Bash(koinon status)" {
				allow = append(allow, rule)
			}
		}
		want := map[string]any{"theme": "dark", "statusLine": map[string]any{"type": "command", "command": "x"},
			"permissions": map[string]any{"deny": []any{"Bash(sudo *)"}, "defaultMode": "auto", "allow": allow}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("settings: %v", got)
		}
		if !bytes.Contains(read(t, path), []byte(`"Read(\u002ftmp)"`)) {
			t.Fatal("add rewrote an existing rule")
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0640 {
			t.Fatal("add changed the file mode")
		}
		after := read(t, path)
		if result, err = claudeRules(dir, true); err != nil || result.Outcome != "present" || !bytes.Equal(read(t, path), after) {
			t.Fatalf("repeat: %+v %v", result, err)
		}
	})
	t.Run("broader rules cover", func(t *testing.T) {
		path := claudeWant[1 : len(ClaudePermissions)-len(claudeCIRunRules)]
		binary := claudeWant[len(ClaudePermissions):]
		dir := t.TempDir()
		for allow, missing := range map[string][]string{
			`["mcp__koinon","Bash(koinon *)","Bash(/opt/koinon/bin/koinon *)","Bash(gh run *)","Bash(git worktree:*)","Bash(git status:*)","Bash(git diff:*)"]`: nil,
			`["mcp__koinon","Bash(koinon *)","Bash(/opt/koinon/bin/koinon *)","Bash(gh run *)","Bash(git worktree *)","Bash(git status *)","Bash(git diff *)"]`: nil,
			`["mcp__koinon","Bash(koinon *)","Bash(/opt/koinon/bin/koinon *)","Bash(gh run *)","Bash(git *)"]`:                                                  nil,
			`["mcp__koinon","Bash(koinon *)","Bash(/opt/koinon/bin/koinon *)","Bash(gh run *)"]`:                                                                claudeCleanupRules,
			`["mcp__koinon__*","Bash(koinon:*)","Bash(/opt/koinon/bin/koinon:*)","Bash(gh:*)"]`:                                                                 claudeCleanupRules,
			`["mcp__koinon","Bash(koinon *)","Bash(gh run:*)"]`:                                                                                                 append(slices.Clone(claudeCleanupRules), binary...),
			`["mcp__koinon","Bash(/opt/koinon/bin/koinon *)","Bash(gh run rerun *)","Bash(gh run view *)"]`:                                                     path,
			`["mcp__koinon","Bash(koinon *)","Bash(/opt/koinon/bin/koinon *)"]`:                                                                                 append(slices.Clone(claudeCleanupRules), claudeCIRunRules...),
		} {
			if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"permissions":{"allow":`+allow+`}}`), 0600); err != nil {
				t.Fatal(err)
			}
			result, err := claudeRules(dir, false)
			if err != nil || !slices.Equal(result.Missing, missing) || (missing == nil) != (result.Outcome == "present") {
				t.Fatalf("%s: %+v %v", allow, result, err)
			}
		}
	})
	t.Run("refusals", func(t *testing.T) {
		for name, content := range map[string]string{
			"settings_invalid": `{"permissions":{"allow":"mcp__koinon__*"}}`,
			"null rule":        `{"permissions":{"allow":["mcp__other__read",null]}}`,
			"number rule":      `{"permissions":{"allow":["mcp__other__read",7]}}`,
			"object rule":      `{"permissions":{"allow":[{"rule":"x"}]}}`,
			"not an object":    `{"permissions":["mcp__koinon__*"]}`,
			"broken":           `{"permissions":`,
		} {
			dir := t.TempDir()
			path := filepath.Join(dir, "settings.json")
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			result, err := claudeRules(dir, false)
			if err != nil || result.Outcome != "unreadable" || result.Reason != "settings_invalid" {
				t.Fatalf("%s check: %+v %v", name, result, err)
			}
			var refused SettingsError
			if _, err := claudeRules(dir, true); !errors.As(err, &refused) || refused.Code != "settings_invalid" {
				t.Fatalf("%s add: %v", name, err)
			}
			if string(read(t, path)) != content {
				t.Fatalf("%s: a refusal changed the settings", name)
			}
		}
		dir := t.TempDir()
		target := filepath.Join(dir, "real.json")
		if err := os.WriteFile(target, []byte(`{}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "settings.json")); err != nil {
			t.Fatal(err)
		}
		if result, err := claudeRules(dir, false); err != nil || result.Reason != "settings_symlink" {
			t.Fatalf("symlink check: %+v %v", result, err)
		}
		if _, err := claudeRules(dir, true); err == nil || string(read(t, target)) != `{}` {
			t.Fatalf("symlink add: %v", err)
		}
	})
}

// claudeWant are the rules that setup recommends for the binary of claudeRules.
var claudeWant = claudePermissions("/opt/koinon/bin/koinon")

func claudeRules(dir string, add bool) (PermissionsResult, error) {
	return Permissions(Options{Family: "claude", ClaudeConfig: dir, Binary: "/opt/koinon/bin/koinon"}, add)
}

// The Claude rules allow the agent-facing commands with and without arguments, for the PATH
// name and for the installed binary, and no command that changes the installation, the
// service, the maintainer's settings or a login (CLI-RULES-550 in PDR 003, Decision 4).
func TestClaudeRulesCoverAgentCommands(t *testing.T) {
	if len(ClaudePermissions) != 2+2*len(ClaudeCommands)+len(claudeCIRunRules)+len(claudeCleanupRules) || ClaudePermissions[0] != "mcp__koinon__*" {
		t.Fatalf("rules: %q", ClaudePermissions)
	}
	for _, command := range []string{"status", "decision", "work", "claim renew", "memory", "room post", "library", "guide", "monitor", "review-worktree"} {
		for _, rule := range []string{"Bash(koinon " + command + ")", "Bash(koinon " + command + " *)",
			"Bash(/opt/koinon/bin/koinon " + command + ")", "Bash(/opt/koinon/bin/koinon " + command + " *)"} {
			if !slices.Contains(claudeWant, rule) {
				t.Errorf("missing %s", rule)
			}
		}
	}
	for _, rule := range claudeWant {
		for _, left := range []string{"install", "uninstall", "upgrade", "serve", "setup", "maintainer", "dashboard",
			"context set", "context enable", "context disable", "context threshold", "sessions", "participant", "cycle-"} {
			if strings.HasPrefix(strings.TrimPrefix(strings.TrimPrefix(rule, "Bash(koinon "), "Bash(/opt/koinon/bin/koinon "), left) {
				t.Errorf("%s allows %s", rule, left)
			}
		}
	}
	if len(claudeWant) != 3+4*len(ClaudeCommands)+len(claudeCIRunRules)+len(claudeCleanupRules) ||
		!slices.Contains(claudeWant, "Bash(/opt/koinon/bin/koinon verdict exec:*)") {
		t.Fatalf("binary rules: %d", len(claudeWant))
	}
	for _, rule := range claudeCleanupRules {
		if !slices.Contains(claudeWant, rule) {
			t.Errorf("missing %s", rule)
		}
	}
	// A path that the shell must quote is quoted, as setup quotes it in commands.
	quoted := claudePermissions("/Users/Synthetic User/koinon's/bin/koinon")
	if want := `Bash('/Users/Synthetic User/koinon'"'"'s/bin/koinon' status *)`; !slices.Contains(quoted, want) {
		t.Fatalf("quoted path: %q", quoted[len(ClaudePermissions):len(ClaudePermissions)+4])
	}
	if got := claudePermissions("koinon"); !slices.Equal(got, ClaudePermissions) {
		t.Fatalf("PATH name only: %q", got)
	}
}

// Setup reports each family's rules and changes none of them.
func TestSetupReportsPermissionRules(t *testing.T) {
	for _, family := range []string{"claude", "codex", "agy", "opencode", "grok"} {
		t.Run(family, func(t *testing.T) {
			dir := t.TempDir()
			cli, _, _ := syntheticCLI(t, family)
			o := Options{Family: family, CLI: cli, Binary: "/opt/koinon/bin/koinon",
				StateDir: filepath.Join(dir, "state"), ClaudeConfig: filepath.Join(dir, "claude"),
				CodexHome: filepath.Join(dir, "codex"), AgyRoot: filepath.Join(dir, "agy"),
				AgySettings: filepath.Join(dir, "agy-cli", "settings.json"), Opencode: xdgOpenCode(t, dir),
				GrokHome: filepath.Join(dir, "grok")}
			report, err := Run(context.Background(), o)
			if err != nil || report.Permissions == nil || report.Permissions.Family != family {
				t.Fatalf("%+v %v", report.Permissions, err)
			}
			want := map[string]string{"claude": "missing", "agy": "missing", "opencode": "missing", "grok": "missing",
				// The synthetic codex CLI writes no config.toml.
				"codex": "unreadable"}[family]
			if report.Permissions.Outcome != want {
				t.Fatalf("outcome %+v, want %s", report.Permissions, want)
			}
			if _, err := os.Stat(filepath.Join(o.CodexHome, "config.toml")); !os.IsNotExist(err) {
				t.Fatalf("setup wrote Codex configuration: %v", err)
			}
			// Antigravity's survey opt-out is the settings file. Setup may create it and must
			// not put permission rules there (#1011).
			if family == "agy" {
				data, err := os.ReadFile(o.AgySettings)
				if err != nil || strings.Contains(string(data), "permissions") || !strings.Contains(string(data), `"showFeedbackSurvey": false`) {
					t.Fatalf("agy survey file: %s %v", data, err)
				}
			}
			// OpenCode's mcp add writes its configuration file; no permission rule is added.
			if data, _ := os.ReadFile(filepath.Join(o.Opencode, "opencode.json")); strings.Contains(string(data), "permission") {
				t.Fatalf("setup wrote OpenCode permission rules: %s", data)
			}
		})
	}
}

func TestCodexApproval(t *testing.T) {
	table := "model = \"x\"\n\n[mcp_servers.other]\ncommand = \"other\"\ndefault_tools_approval_mode = \"prompt\"\n\n[mcp_servers.koinon]\ncommand = \"/opt/k\" # the binary\nargs = [\"mcp\"]\n\n# a note\n[mcp_servers.koinon.env]\nKOINON = \"1\"\n"
	cases := []struct {
		name, before, after, outcome, reason string
	}{
		{"insert after the last key", table, strings.Replace(table, "args = [\"mcp\"]\n", "args = [\"mcp\"]\ndefault_tools_approval_mode = \"approve\"\n", 1), "added", ""},
		{"last table without newline", "[mcp_servers.koinon]\ncommand = \"/opt/k\"", "[mcp_servers.koinon]\ncommand = \"/opt/k\"\ndefault_tools_approval_mode = \"approve\"\n", "added", ""},
		{"quoted header", "[mcp_servers.\"koinon\"]\ncommand = \"k\"\n", "[mcp_servers.\"koinon\"]\ncommand = \"k\"\ndefault_tools_approval_mode = \"approve\"\n", "added", ""},
		{"present", "[mcp_servers.koinon]\ndefault_tools_approval_mode = 'approve' # ok\n", "", "present", ""},
		{"different", "[mcp_servers.koinon]\ndefault_tools_approval_mode = \"prompt\"\n", "", "different", ""},
		{"no table", "[mcp_servers.other]\ncommand = \"x\"\n", "", "unreadable", "settings_no_server"},
		{"absent file", "", "", "unreadable", "settings_no_server"},
		{"two tables", "[mcp_servers.koinon]\n[mcp_servers.koinon]\n", "", "unreadable", "settings_invalid"},
		{"invalid TOML", "[mcp_servers.koinon\n", "", "unreadable", "settings_invalid"},
		{"quoted key present", "[mcp_servers.koinon]\ncommand = \"k\"\n\"default_tools_approval_mode\" = \"approve\"\n", "", "present", ""},
		{"quoted key different", "[mcp_servers.koinon]\n'default_tools_approval_mode' = \"prompt\"\n", "", "different", ""},
		{"dotted key elsewhere", "[mcp_servers]\nkoinon.default_tools_approval_mode = \"approve\"\nkoinon.command = \"k\"\n", "", "present", ""},
		{"no table header", "[mcp_servers]\nkoinon.command = \"k\"\n", "", "missing", "settings_unusual"},
		// A header line inside a string is not the table: the line would land at the top level.
		{"header in a string", "note = \"\"\"\n[mcp_servers.koinon]\nx\n\"\"\"\n[mcp_servers]\nkoinon.command = \"k\"\n", "", "missing", "settings_unusual"},
		{"inline table", "mcp_servers.koinon = { command = \"k\" }\n", "", "missing", "settings_unusual"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			if c.name != "absent file" {
				if err := os.WriteFile(path, []byte(c.before), 0640); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, 0640); err != nil {
					t.Fatal(err)
				}
			}
			o := Options{Family: "codex", CodexHome: dir}
			rulesDir := filepath.Join(dir, "rules")
			if err := os.Mkdir(rulesDir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(rulesDir, "koinon.rules"), []byte(strings.Join(codexBaseCommandRules, "\n")+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			check, err := Permissions(o, false)
			wantCheck, checkReason := c.outcome, c.reason
			if wantCheck == "added" {
				wantCheck = "missing"
			}
			if wantCheck == "missing" {
				// Only the write finds an unusual layout.
				checkReason = ""
			}
			if err != nil || check.Outcome != wantCheck || check.Reason != checkReason || check.SettingsFile != path {
				t.Fatalf("check: %+v %v", check, err)
			}
			result, err := Permissions(o, true)
			if c.reason != "" {
				var refused SettingsError
				if !errors.As(err, &refused) || refused.Code != c.reason {
					t.Fatalf("add: %+v %v", result, err)
				}
			} else if err != nil || result.Outcome != c.outcome {
				t.Fatalf("add: %+v %v", result, err)
			}
			data, _ := os.ReadFile(path)
			want := c.after
			if want == "" {
				want = c.before
			}
			if string(data) != want {
				t.Fatalf("file:\n%s\nwant:\n%s", data, want)
			}
			if c.outcome == "added" {
				var config map[string]any
				if _, err := toml.Decode(string(data), &config); err != nil {
					t.Fatalf("written file is not TOML: %v", err)
				}
				if info, _ := os.Stat(path); info.Mode().Perm() != 0640 {
					t.Fatal("add changed the file mode")
				}
				if again, err := Permissions(o, true); err != nil || again.Outcome != "present" {
					t.Fatalf("repeat: %+v %v", again, err)
				}
			}
		})
	}
}

func TestAgySharedOfferShowsWorkspaceScope(t *testing.T) {
	var out bytes.Buffer
	showMissingPermissions(&out, Options{Family: "agy"}, agyPermissions(AgyCheckFacts{}))
	if !strings.Contains(out.String(), "shared Koinon and Git check rules to add to your user settings. These grants apply in all workspaces:") {
		t.Fatalf("shared offer did not explain its scope: %s", &out)
	}
}

func TestAgyAllowList(t *testing.T) {
	dir := t.TempDir()
	o := Options{Family: "agy", AgySettings: filepath.Join(dir, "antigravity-cli", "settings.json")}
	if err := os.MkdirAll(filepath.Dir(o.AgySettings), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.AgySettings, []byte(`{"permissions":{"allow":["command(ls)","command(koinon)","command(git)"],"deny":["command(git push)"]},"trustedWorkspaces":["/w"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	o.AgyChecks = AgyCheckFacts{required: []agyCommandGrant{agyProjectGrants[0], agyProjectGrants[2]}}
	want := append([]string{"mcp(koinon/*)"}, o.AgyChecks.rules()...)
	result, err := Permissions(o, false)
	if err != nil || result.Outcome != "missing" || !slices.Equal(result.Missing, want) {
		t.Fatalf("check: %+v %v", result, err)
	}
	if result, err = Permissions(o, true); err != nil || result.Outcome != "added" || !slices.Equal(result.Added, want) {
		t.Fatalf("add: %+v %v", result, err)
	}
	var got map[string]any
	data, _ := os.ReadFile(o.AgySettings)
	if json.Unmarshal(data, &got) != nil || !reflect.DeepEqual(got, map[string]any{
		"permissions": map[string]any{
			"allow": []any{"command(ls)", "command(koinon)", "command(git)", "mcp(koinon/*)", agyProjectGrants[0].rule(), agyProjectGrants[2].rule()},
			"deny":  []any{"command(git push)"},
		},
		"trustedWorkspaces": []any{"/w"}}) {
		t.Fatalf("settings: %s", data)
	}
	if again, err := Permissions(o, true); err != nil || again.Outcome != "present" {
		t.Fatalf("repeat: %+v %v", again, err)
	}
	if err := os.WriteFile(o.AgySettings, []byte(`{"permissions":{"allow":[null]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var refused SettingsError
	if _, err := Permissions(o, true); !errors.As(err, &refused) || !strings.Contains(refused.Message, "Antigravity settings") {
		t.Fatalf("refusal: %v", err)
	}
}

func TestAgyGuidePrefixCoversSectionRule(t *testing.T) {
	o := Options{Family: "agy", AgySettings: filepath.Join(t.TempDir(), "settings.json")}
	if err := os.WriteFile(o.AgySettings, []byte(`{"permissions":{"allow":["mcp(koinon/*)","command(koinon guide --agent agy)"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := Permissions(o, false)
	if err != nil || slices.Contains(result.Missing, agyGuideSectionRule()) {
		t.Fatalf("section rule: %+v %v", result, err)
	}
}

func TestAgySectionRuleMissingWithoutKoinonPrefix(t *testing.T) {
	o := Options{Family: "agy", AgySettings: filepath.Join(t.TempDir(), "settings.json")}
	if err := os.WriteFile(o.AgySettings, []byte(`{"permissions":{"allow":["command(ls)"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := Permissions(o, false)
	if err != nil || !slices.Contains(result.Missing, agyGuideSectionRule()) {
		t.Fatalf("section rule: %+v %v", result, err)
	}
}

func TestAgyVerdictRuleUsesStandaloneArguments(t *testing.T) {
	pattern := regexp.MustCompile(strings.TrimSuffix(strings.TrimPrefix(agyVerdictRule, "command(regex:"), ")"))
	const exec = "koinon verdict exec --reference FIXTURE -- git push --force-with-lease=refs/heads/feature: https://github.com/owner/repo.git deadbeef:refs/heads/feature"
	if !pattern.MatchString(exec) {
		t.Fatal("the documented verdict command shape must match the native rule")
	}
	for _, command := range []string{exec + " && true", exec + "; true", exec + " > fixture", exec + "\ntrue",
		"koinon verdict help", "koinon verdict exec --reference FIXTURE --", "git push origin feature"} {
		if pattern.MatchString(command) {
			t.Errorf("native verdict rule matched %q", command)
		}
	}
}

func TestAgyExistingCommandRulesCoverChecks(t *testing.T) {
	for _, rules := range []string{
		`"command(*)"`,
		`"command(koinon guide --agent agy)","command(koinon verdict exec)","command(koinon review-worktree)","command(git diff --check)","command(go test)","command(git worktree)","command(git status)","command(git branch)","command(rm)"`,
	} {
		o := Options{Family: "agy", AgySettings: filepath.Join(t.TempDir(), "settings.json"),
			AgyChecks: AgyCheckFacts{required: []agyCommandGrant{agyProjectGrants[0]}}}
		data := []byte(`{"permissions":{"allow":["mcp(koinon/*)",` + rules + `]}}`)
		if err := os.WriteFile(o.AgySettings, data, 0600); err != nil {
			t.Fatal(err)
		}
		result, err := Permissions(o, true)
		if err != nil || result.Outcome != "present" || len(result.Added) != 0 {
			t.Fatalf("covering rules %s: %+v %v", rules, result, err)
		}
		after, err := os.ReadFile(o.AgySettings)
		if err != nil || string(after) != string(data) {
			t.Fatalf("covering rules changed: %s %v", after, err)
		}
	}
}

func TestCodexOffersVerdictRuleWithExistingConfig(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(root, "config.toml")
	rules := filepath.Join(root, "rules", "koinon.rules")
	const config = "[mcp_servers.koinon]\ncommand = 'k'\n"
	const existing = `prefix_rule(pattern=["koinon", "guide", "--agent", "codex"], decision="allow")`
	if err := os.WriteFile(settings, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(rules), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rules, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "codex", CodexHome: root}
	var want []string
	want = append(want, CodexPermissions...)
	for _, rule := range codexBaseCommandRules {
		if rule != existing {
			want = append(want, rule)
		}
	}
	result, err := Permissions(o, false)
	if err != nil || result.Outcome != "missing" || result.SettingsFile != settings || result.AdditionalSettingsFile != rules || !slices.Equal(result.Missing, want) {
		t.Fatalf("report: %+v %v", result, err)
	}
	observe, err := os.ReadFile(rules)
	if err != nil || string(observe) != existing {
		t.Fatalf("non-terminal setup changed command rules: %q %v", observe, err)
	}
	var tell bytes.Buffer
	result, err = Offer(o, Permissions, func(prompt string) (bool, error) {
		if !strings.Contains(prompt, settings) || !strings.Contains(prompt, rules) || !strings.Contains(tell.String(), codexVerdictRule) {
			t.Fatalf("incomplete offer: %s %s", prompt, tell.String())
		}
		return true, nil
	}, &tell)
	if err != nil || result.Outcome != "added" || !slices.Equal(result.Added, want) {
		t.Fatalf("add: %+v %v", result, err)
	}
	data, err := os.ReadFile(rules)
	wantRules := existing + "\n" + strings.Join(want[len(CodexPermissions):], "\n") + "\n"
	if err != nil || string(data) != wantRules {
		t.Fatalf("rules: %q %v", data, err)
	}
	if result, err = Permissions(o, true); err != nil || result.Outcome != "present" || len(result.Added) != 0 {
		t.Fatalf("repeat: %+v %v", result, err)
	}
}

func TestCodexVerdictAllowPrefixRemainsUntouched(t *testing.T) {
	ciRules := strings.Join(codexBaseCommandRules[1:3], "\n") + "\n"
	for _, rule := range []string{
		`prefix_rule(pattern=["koinon","verdict","exec"],decision="allow")`,
		`prefix_rule(pattern=['koinon'], decision='allow')`,
		`prefix_rule( pattern = ["koinon", "verdict", ], decision = "allow" ) # existing`,
		"prefix_rule(\n    pattern = [\"koinon\", \"verdict\", \"exec\"],\n    decision = \"allow\",\n)",
	} {
		t.Run(rule, func(t *testing.T) {
			root := t.TempDir()
			config := []byte("[mcp_servers.koinon]\ncommand = 'k'\ndefault_tools_approval_mode = 'approve'\n")
			if err := os.WriteFile(filepath.Join(root, "config.toml"), config, 0600); err != nil {
				t.Fatal(err)
			}
			rules := filepath.Join(root, "rules", "koinon.rules")
			if err := os.Mkdir(filepath.Dir(rules), 0700); err != nil {
				t.Fatal(err)
			}
			content := rule + "\n" + ciRules
			if err := os.WriteFile(rules, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			var wantCleanup []string
			for _, entry := range codexCleanupRuleEntries {
				if !codexAllowPrefixMatches([]byte(rule), entry.tokens) {
					wantCleanup = append(wantCleanup, entry.rule)
				}
			}
			for _, apply := range []bool{false, true} {
				result, err := Permissions(Options{Family: "codex", CodexHome: root}, apply)
				wantOutcome, wantMissing, wantAdded := "missing", wantCleanup, []string(nil)
				if apply {
					wantOutcome, wantMissing, wantAdded = "added", nil, wantCleanup
				}
				if err != nil || result.Outcome != wantOutcome || !slices.Equal(result.Missing, wantMissing) || !slices.Equal(result.Added, wantAdded) {
					t.Fatalf("permissions apply=%v: %+v, %v", apply, result, err)
				}
			}
			if got, err := os.ReadFile(rules); err != nil || string(got) != content+strings.Join(wantCleanup, "\n")+"\n" {
				t.Fatalf("rules changed: %q, %v", got, err)
			}
		})
	}
}

func TestCodexVerdictRuleKeepsDifferentApprovalMode(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "config.toml")
	rules := filepath.Join(root, "rules", "koinon.rules")
	const original = "[mcp_servers.koinon]\ncommand = 'k'\ndefault_tools_approval_mode = 'prompt'\n"
	if err := os.WriteFile(config, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{Family: "codex", CodexHome: root}
	check, err := Permissions(o, false)
	if err != nil || check.Outcome != "different" || check.SettingsFile != config || check.AdditionalSettingsFile != rules ||
		!slices.Equal(check.Different, []string{`default_tools_approval_mode = "prompt"`}) ||
		!slices.Equal(check.Missing, codexBaseCommandRules) {
		t.Fatalf("check: %+v, %v", check, err)
	}
	result, err := Offer(o, Permissions, func(q string) (bool, error) {
		if want := "Add them to " + rules + "?"; q != want {
			t.Fatalf("question = %q, want %q", q, want)
		}
		return true, nil
	}, io.Discard)
	if err != nil || result.Outcome != "different" || result.SettingsFile != config ||
		!slices.Equal(result.AddedSettingsFiles(), []string{rules}) || !slices.Equal(result.Added, codexBaseCommandRules) {
		t.Fatalf("offer: %+v, %v", result, err)
	}
	if data, err := os.ReadFile(config); err != nil || string(data) != original {
		t.Fatalf("config: %q, %v", data, err)
	}
	if data, err := os.ReadFile(rules); err != nil || string(data) != strings.Join(codexBaseCommandRules, "\n")+"\n" {
		t.Fatalf("command rule file: %s, %v", data, err)
	}
	if again, err := Permissions(o, true); err != nil || again.Outcome != "different" || len(again.Missing)+len(again.Added) != 0 {
		t.Fatalf("repeat: %+v, %v", again, err)
	}
}

func TestOfferWithDifferentAndMissingRules(t *testing.T) {
	for _, family := range []string{"claude", "agy", "codex", "opencode", "grok", "deepseek"} {
		t.Run(family, func(t *testing.T) {
			inspect := PermissionsResult{
				Family: family, SettingsFile: "primary", Outcome: "different",
				Different: []string{"existing rule"}, Missing: []string{"missing rule"},
			}
			if family == "codex" {
				inspect.AdditionalSettingsFile = "secondary"
			}
			asked, added := false, false
			var tell bytes.Buffer
			result, err := Offer(Options{Family: family}, func(_ Options, add bool) (PermissionsResult, error) {
				added = add
				return inspect, nil
			}, func(prompt string) (bool, error) {
				asked = true
				if prompt != "Add them to secondary?" {
					t.Fatalf("unexpected prompt %q", prompt)
				}
				return true, nil
			}, &tell)
			wantOffer := family == "codex"
			if err != nil || !reflect.DeepEqual(result, inspect) || asked != wantOffer || added != wantOffer ||
				!strings.Contains(tell.String(), "kept your setting") || strings.Contains(tell.String(), "missing rule") != wantOffer {
				t.Fatalf("result %+v, error %v, asked %t, added %t, output %q", result, err, asked, added, tell.String())
			}
		})
	}
}

func TestOpenCodeOfferKeepsDifferentPermission(t *testing.T) {
	root := t.TempDir()
	settings := filepath.Join(root, "opencode.json")
	original := []byte(`{"permission":{"koinon_*":"ask"}}`)
	if err := os.WriteFile(settings, original, 0600); err != nil {
		t.Fatal(err)
	}
	var tell bytes.Buffer
	result, err := Offer(Options{Family: "opencode", Opencode: root}, Permissions, func(prompt string) (bool, error) {
		t.Fatalf("unexpected OpenCode prompt %q", prompt)
		return false, nil
	}, &tell)
	if err != nil || result.Outcome != "different" || len(result.Different) != 1 || len(result.Missing) != len(openCodeBashAllows) ||
		!strings.Contains(tell.String(), "kept your setting") {
		t.Fatalf("result %+v, error %v, output %q", result, err, tell.String())
	}
	if got, err := os.ReadFile(settings); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("settings %q, error %v", got, err)
	}
}

func TestCodexOfferReadsConfigWhenCommandRulesAreUnreadable(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "config.toml")
	rules := filepath.Join(root, "rules", "koinon.rules")
	if err := os.WriteFile(config, []byte("[mcp_servers.koinon]\ncommand = 'k'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(rules), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("unreadable-target", rules); err != nil {
		t.Fatal(err)
	}
	var tell bytes.Buffer
	prompted := false
	result, err := Offer(Options{Family: "codex", CodexHome: root}, Permissions, func(prompt string) (bool, error) {
		prompted = true
		if want := "Add them to " + config + "?"; prompt != want {
			t.Fatalf("prompt %q, want %q", prompt, want)
		}
		// A rule that becomes readable at confirmation still needs its own offer.
		return true, os.Remove(rules)
	}, &tell)
	if err != nil || !prompted || result.Outcome != "added" || !slices.Equal(result.AddedSettingsFiles(), []string{config}) ||
		!slices.Equal(result.Added, CodexPermissions) || !strings.Contains(tell.String(), rules) {
		t.Fatalf("result %+v, error %v, output %q", result, err, tell.String())
	}
	if _, err := os.Stat(rules); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unoffered command rule was written: %v", err)
	}
}

func TestCodexOfferReportsPartialAdd(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "config.toml")
	rules := filepath.Join(root, "rules", "koinon.rules")
	if err := os.WriteFile(config, []byte("[mcp_servers.koinon]\ncommand = 'k'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// A nonempty directory at the temporary path prevents writing the rule file.
	blocker := filepath.Join(root, "rules", ".koinon.rules.koinon")
	if err := os.MkdirAll(filepath.Join(blocker, "occupied"), 0700); err != nil {
		t.Fatal(err)
	}
	var tell bytes.Buffer
	result, err := Offer(Options{Family: "codex", CodexHome: root}, Permissions, func(prompt string) (bool, error) {
		if want := "Add them to " + config + " and " + rules + "?"; prompt != want {
			t.Fatalf("prompt %q, want %q", prompt, want)
		}
		return true, nil
	}, &tell)
	if err != nil || result.Outcome != "added" || result.Reason == "" || !slices.Equal(result.AddedSettingsFiles(), []string{config}) ||
		result.AdditionalSettingsFile != rules || !slices.Equal(result.Added, CodexPermissions) ||
		!strings.Contains(tell.String(), "could not add remaining rules") {
		t.Fatalf("result %+v, error %v, output %q", result, err, tell.String())
	}
	if data, err := os.ReadFile(config); err != nil || !bytes.Contains(data, []byte(CodexPermissions[0])) {
		t.Fatalf("config %q, error %v", data, err)
	}
	if _, err := os.Stat(rules); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("command rules file: %v", err)
	}
}

func TestCodexOfferKeepsDifferentConfigWhenCommandRuleWriteFails(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "config.toml")
	rules := filepath.Join(root, "rules", "koinon.rules")
	original := []byte("[mcp_servers.koinon]\ncommand = 'k'\ndefault_tools_approval_mode = 'prompt'\n")
	if err := os.WriteFile(config, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "rules", ".koinon.rules.koinon", "occupied"), 0700); err != nil {
		t.Fatal(err)
	}
	var tell bytes.Buffer
	result, err := Offer(Options{Family: "codex", CodexHome: root}, Permissions, func(prompt string) (bool, error) {
		if want := "Add them to " + rules + "?"; prompt != want {
			t.Fatalf("prompt %q, want %q", prompt, want)
		}
		return true, nil
	}, &tell)
	if err != nil || result.Outcome != "different" || result.SettingsFile != config ||
		result.AdditionalSettingsFile != rules || !strings.Contains(result.CommandRuleNote, "koinon.rules") ||
		!strings.Contains(tell.String(), "command rule skipped") || len(result.Added) != 0 {
		t.Fatalf("result %+v, error %v, output %q", result, err, tell.String())
	}
	if data, err := os.ReadFile(config); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("config %q, error %v", data, err)
	}
}

func openCodeAllowedBash() map[string]any {
	bash := map[string]any{}
	for _, command := range openCodeBashAllows {
		bash[command] = "allow"
	}
	return bash
}

func TestOpenCodePermission(t *testing.T) {
	guide := `"koinon guide --agent opencode":"allow"`
	managed := `"koinon guide --agent opencode --section managed-cycle":"allow"`
	allowed := openCodeAllowedBash()
	merged := openCodeAllowedBash()
	merged["sudo *"] = "deny"
	allowedJSON, err := json.Marshal(allowed)
	if err != nil {
		t.Fatal(err)
	}
	present := `{"permission":{"koinon_*":"allow","bash":` + string(allowedJSON) + `}}`
	cases := []struct {
		name, before, outcome string
		after                 map[string]any // the permission member after add; nil: file unchanged
	}{
		{"absent file", "", "added", map[string]any{"koinon_*": "allow", "bash": allowed}},
		{"merge", `{"mcp":{},"permission":{"other_*":"ask","bash":{"sudo *":"deny"}}}`, "added",
			map[string]any{"other_*": "ask", "bash": merged, "koinon_*": "allow"}},
		{"existing full guide", `{"permission":{"koinon_*":"allow","bash":{` + guide + `}}}`, "added",
			map[string]any{"koinon_*": "allow", "bash": allowed}},
		{"present", present, "present", nil},
		{"allow everything", `{"permission":"allow"}`, "present", nil},
		{"ask everything", `{"permission":"ask"}`, "different", nil},
		// A different rule leaves the whole file as it is (#449).
		{"bash action", `{"permission":{"bash":"ask"}}`, "different", nil},
		{"different server rule", `{"permission":{"koinon_*":"deny","bash":{}}}`, "different", nil},
		{"different guide rule", `{"permission":{"bash":{` + strings.Replace(guide, "allow", "ask", 1) + `}}}`, "different", nil},
		{"different managed guide rule", `{"permission":{"bash":{` + strings.Replace(managed, "allow", "deny", 1) + `}}}`, "different", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "opencode.json")
			if c.before != "" {
				if err := os.WriteFile(path, []byte(c.before), 0600); err != nil {
					t.Fatal(err)
				}
			}
			o := Options{Family: "opencode", Opencode: dir}
			result, err := Permissions(o, true)
			if err != nil || result.Outcome != c.outcome {
				t.Fatalf("add: %+v %v", result, err)
			}
			data, _ := os.ReadFile(path)
			if c.after == nil {
				if string(data) != c.before {
					t.Fatalf("file changed: %s", data)
				}
				return
			}
			var got map[string]any
			if json.Unmarshal(data, &got) != nil || !reflect.DeepEqual(got["permission"], any(c.after)) {
				t.Fatalf("permission: %s", data)
			}
			if again, err := Permissions(o, true); err != nil || (again.Outcome != "present" && again.Outcome != "different") || again.Added != nil {
				t.Fatalf("repeat: %+v %v", again, err)
			}
		})
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "opencode.jsonc"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if result, err := Permissions(Options{Family: "opencode", Opencode: dir}, false); err != nil || result.Reason != "settings_jsonc" {
		t.Fatalf("jsonc: %+v %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "opencode.json")); !os.IsNotExist(err) {
		t.Fatal("jsonc check wrote opencode.json")
	}
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "opencode.json"), []byte(`{"permission":{"koinon_*":7}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Permissions(Options{Family: "opencode", Opencode: bad}, true); err == nil {
		t.Fatal("a non-action rule was accepted")
	}
}

func TestInspectReadsOnly(t *testing.T) {
	dir := t.TempDir()
	cli, _, log := syntheticCLI(t, "claude")
	o := Options{Family: "claude", CLI: cli, Binary: "/opt/koinon/bin/koinon", StateDir: filepath.Join(dir, "state"),
		ClaudeConfig: filepath.Join(dir, "claude")}
	// "No MCP server named koinon" is an answer: the server is not there (#551).
	if in := Inspect(context.Background(), o); in.CLI != cli || in.Configured || in.Error != "" || in.Permissions == nil || in.Permissions.Outcome != "missing" {
		t.Fatalf("before setup: %+v", in)
	}
	if _, err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(log)
	if in := Inspect(context.Background(), o); !in.Configured {
		t.Fatalf("after setup: %+v", in)
	}
	after, _ := os.ReadFile(log)
	if calls := strings.TrimPrefix(string(after), string(before)); calls != "mcp get koinon\n" {
		t.Fatalf("inspect ran %q", calls)
	}
	// A CLI that fails is not read, which differs from a missing server.
	if in := Inspect(context.Background(), Options{Family: "claude", CLI: filepath.Join(dir, "none"), Binary: o.Binary}); in.Configured || in.Error == "" || in.Permissions == nil {
		t.Fatalf("missing CLI: %+v", in)
	}
	t.Setenv("PATH", dir)
	if in := Inspect(context.Background(), Options{Family: "codex", Binary: o.Binary}); in.CLI != "" || in.Permissions != nil {
		t.Fatalf("no CLI on PATH: %+v", in)
	}
}

// A CLI child that holds the output open does not hold an inspection past its context. Output
// that has not ended after a clean exit, where a child may still write the entry, is an error
// too, not an answer (#551).
func TestInspectBoundsAHeldPipe(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "codex")
	inspect := func(ctx context.Context) (Inspection, time.Duration) {
		start := time.Now()
		in := Inspect(ctx, Options{Family: "codex", CLI: cli, Binary: "/opt/koinon/bin/koinon", StateDir: filepath.Join(dir, "state")})
		return in, time.Since(start)
	}
	os.WriteFile(cli, []byte("#!/bin/sh\nsleep 3 &\nwait\n"), 0700)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if in, elapsed := inspect(ctx); elapsed > time.Second || in.Error == "" || in.Configured {
		t.Fatalf("stopped CLI: %+v after %s", in, elapsed)
	}
	os.WriteFile(cli, []byte("#!/bin/sh\n(sleep 1; echo '{\"name\":\"koinon\"}') &\necho starting\n"), 0700)
	if in, elapsed := inspect(context.Background()); elapsed > 900*time.Millisecond || in.Error == "" || in.Configured {
		t.Fatalf("clean exit with a writing child: %+v after %s", in, elapsed)
	}
	// A missing-server answer counts only when its output ended: a child may still write the
	// entry, with a clean or a failed exit.
	for _, status := range []string{"0", "1"} {
		os.WriteFile(cli, []byte("#!/bin/sh\n(sleep 1; echo '{\"name\":\"koinon\"}') &\necho \"No MCP server named 'koinon' found.\"\nexit "+status+"\n"), 0700)
		if in, elapsed := inspect(context.Background()); elapsed > 900*time.Millisecond || in.Error == "" || in.Configured {
			t.Fatalf("exit %s, open output after the missing-server answer: %+v after %s", status, in, elapsed)
		}
	}
	os.WriteFile(cli, []byte("#!/bin/sh\necho \"No MCP server named 'koinon' found.\"\nexit 1\n"), 0700)
	if in, _ := inspect(context.Background()); in.Error != "" || in.Configured {
		t.Fatalf("completed missing-server answer: %+v", in)
	}
	os.WriteFile(cli, []byte("#!/bin/sh\n(sleep 1; echo '{\"name\":\"koinon\"}') &\necho starting\n"), 0700)
	// Setup's own runs keep waiting for the whole output.
	if out, err := runCLI(context.Background(), cli); err != nil || !strings.Contains(out, "koinon") {
		t.Fatalf("setup run: %q %v", out, err)
	}
}

func TestClaudeProjectCheckRules(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	baseAllow := append([]string{"mcp__koinon", "Bash(koinon *)", "Bash(gh run:*)"}, claudeCleanupRules...)
	baseJSON, err := json.Marshal(map[string]any{"permissions": map[string]any{"allow": baseAllow}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, baseJSON, 0600); err != nil {
		t.Fatal(err)
	}
	facts := AgyCheckFacts{
		Source:   "/repo/.koinon/skills/check.md",
		commands: []string{"go vet ./...", "gofmt -l .", "go test -race -timeout 30m ./..."},
	}
	o := Options{Family: "claude", ClaudeConfig: dir, Binary: "koinon", AgyChecks: facts}
	got, err := Permissions(o, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Bash(go vet ./...)", "Bash(gofmt -l .)", "Bash(go test -race -timeout 30m ./...)"}
	if got.Outcome != "missing" || got.ProjectCheckSource != facts.Source || !slices.Equal(got.Missing, want) {
		t.Fatalf("missing: %+v, want %v", got, want)
	}
	var told bytes.Buffer
	res, err := Offer(o, Permissions, func(string) (bool, error) { return true, nil }, &told)
	if err != nil || res.Outcome != "added" || !slices.Equal(res.Added, want) {
		t.Fatalf("offer: %+v, %v", res, err)
	}
	if !strings.Contains(told.String(), `claude: project check rules selected by "/repo/.koinon/skills/check.md"`) ||
		!strings.Contains(told.String(), "apply in all workspaces") {
		t.Fatalf("offer output: %s", told.String())
	}
	if again, err := Permissions(o, false); err != nil || again.Outcome != "present" {
		t.Fatalf("after add: %+v, %v", again, err)
	}
	broadAllow := append(append([]string{"mcp__koinon", "Bash(koinon *)", "Bash(gh run:*)"}, claudeCleanupRules...), "Bash(go test *)", "Bash(go vet:*)", "Bash(gofmt *)")
	broadJSON, err := json.Marshal(map[string]any{"permissions": map[string]any{"allow": broadAllow}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, broadJSON, 0600); err != nil {
		t.Fatal(err)
	}
	if covered, err := Permissions(o, false); err != nil || covered.Outcome != "present" {
		t.Fatalf("broader prefix cover: %+v, %v", covered, err)
	}
}

func TestCodexProjectCheckRules(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, "config.toml")
	rulesPath := filepath.Join(home, "rules", "koinon.rules")
	if err := os.WriteFile(config, []byte("[mcp_servers.koinon]\ncommand = 'k'\ndefault_tools_approval_mode = \"approve\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(rulesPath), 0700); err != nil {
		t.Fatal(err)
	}
	baseRules := strings.Join(codexBaseCommandRules, "\n") + "\n"
	if err := os.WriteFile(rulesPath, []byte(baseRules), 0600); err != nil {
		t.Fatal(err)
	}
	facts := AgyCheckFacts{
		Source:      "/repo/.koinon/skills/check.md",
		FocusedNote: "Focused Go check rule was not offered here; run setup from the main checkout with an in-place .git directory to offer it.",
		commands:    []string{"go vet ./...", "gofmt -l .", "go test -race -timeout 30m ./..."},
	}
	o := Options{Family: "codex", CodexHome: home, AgyChecks: facts}
	want := []string{
		`prefix_rule(pattern=["koinon", "check-run", "go", "vet", "./..."], decision="allow")`,
		`prefix_rule(pattern=["gofmt", "-l", "."], decision="allow")`,
		`prefix_rule(pattern=["koinon", "check-run", "go", "test", "-race", "-timeout", "30m", "./..."], decision="allow")`,
	}
	got, err := Permissions(o, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != "missing" || got.ProjectCheckSource != facts.Source || got.ProjectCheckNote != "" || !slices.Equal(got.Missing, want) {
		t.Fatalf("missing: %+v, want %v", got, want)
	}
	var told bytes.Buffer
	res, err := Offer(o, Permissions, func(string) (bool, error) { return true, nil }, &told)
	if err != nil || res.Outcome != "added" || !slices.Equal(res.Added, want) {
		t.Fatalf("offer: %+v, %v", res, err)
	}
	if !strings.Contains(told.String(), `codex: project check rules selected by "/repo/.koinon/skills/check.md"`) {
		t.Fatalf("offer output: %s", told.String())
	}
	if again, err := Permissions(o, false); err != nil || again.Outcome != "present" {
		t.Fatalf("after add: %+v, %v", again, err)
	}
	shorter := baseRules +
		"prefix_rule(pattern=['koinon', 'check-run'], decision='allow')\n" +
		"prefix_rule(pattern=['gofmt', '-l'], decision='allow')\n"
	if err := os.WriteFile(rulesPath, []byte(shorter), 0600); err != nil {
		t.Fatal(err)
	}
	if covered, err := Permissions(o, false); err != nil || covered.Outcome != "present" {
		t.Fatalf("shorter prefix cover: %+v, %v", covered, err)
	}
	if err := os.WriteFile(rulesPath, []byte(baseRules), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("[mcp_servers.koinon]\ncommand = 'k'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	both, err := Permissions(o, true)
	if err != nil || both.Outcome != "added" {
		t.Fatalf("both files add: %+v, %v", both, err)
	}
	if files := both.AddedSettingsFiles(); !slices.Equal(files, []string{config, rulesPath}) {
		t.Fatalf("added files = %v, want %v", files, []string{config, rulesPath})
	}
	if grokRes, err := Permissions(Options{Family: "grok", AgyChecks: facts}, false); err != nil || grokRes.ProjectCheckNote != "" {
		t.Fatalf("grok leaked focused note: %+v %v", grokRes, err)
	}
}

var codexBaseCommandRules = append([]string{
	codexVerdictRule,
	`prefix_rule(pattern=["gh", "run", "rerun"], decision="allow")`,
	`prefix_rule(pattern=["gh", "run", "view"], decision="allow")`,
}, codexCleanupRules...)

// #876: install and setup offer gh run rerun and gh run view allow rules for Claude and Codex.
func TestPermissionsCIRunRulesClaudeAndCodex(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		dir := t.TempDir()
		settings := filepath.Join(dir, "settings.json")
		baseAllow := append([]string{"mcp__koinon", "Bash(koinon *)"}, claudeCleanupRules...)
		raw, err := json.Marshal(map[string]any{"permissions": map[string]any{"allow": baseAllow}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settings, raw, 0600); err != nil {
			t.Fatal(err)
		}
		o := Options{Family: "claude", ClaudeConfig: dir, Binary: "koinon"}
		check, err := Permissions(o, false)
		if err != nil || check.Outcome != "missing" || !slices.Equal(check.Missing, claudeCIRunRules) {
			t.Fatalf("check: %+v %v", check, err)
		}
		added, err := Permissions(o, true)
		if err != nil || added.Outcome != "added" || !slices.Equal(added.Added, claudeCIRunRules) {
			t.Fatalf("add: %+v %v", added, err)
		}
		if present, err := Permissions(o, false); err != nil || present.Outcome != "present" {
			t.Fatalf("present: %+v %v", present, err)
		}
		data, err := os.ReadFile(settings)
		if err != nil || !strings.Contains(string(data), `"Bash(gh run rerun:*)"`) || !strings.Contains(string(data), `"Bash(gh run view:*)"`) {
			t.Fatalf("settings missing gh run rules: %s %v", data, err)
		}
	})
	t.Run("codex", func(t *testing.T) {
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[mcp_servers.koinon]\ncommand = 'k'\ndefault_tools_approval_mode = \"approve\"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		rulesPath := filepath.Join(home, "rules", "koinon.rules")
		if err := os.MkdirAll(filepath.Dir(rulesPath), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rulesPath, []byte(codexVerdictRule+"\n"+strings.Join(codexCleanupRules, "\n")+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		o := Options{Family: "codex", CodexHome: home}
		want := codexBaseCommandRules[1:3]
		check, err := Permissions(o, false)
		if err != nil || check.Outcome != "missing" || !slices.Equal(check.Missing, want) {
			t.Fatalf("check: %+v %v", check, err)
		}
		added, err := Permissions(o, true)
		if err != nil || added.Outcome != "added" || !slices.Equal(added.Added, want) {
			t.Fatalf("add: %+v %v", added, err)
		}
		if present, err := Permissions(o, false); err != nil || present.Outcome != "present" {
			t.Fatalf("present: %+v %v", present, err)
		}
		data, err := os.ReadFile(rulesPath)
		if err != nil || !strings.Contains(string(data), want[0]) || !strings.Contains(string(data), want[1]) {
			t.Fatalf("rules file missing gh run rules: %s %v", data, err)
		}
	})
}

func TestOpenCodeFinalMatchAllowsExactAskCoveredByLaterWildcard(t *testing.T) {
	root := t.TempDir()
	var entries []string
	for _, cmd := range openCodeBashAllows {
		act := "allow"
		if cmd == "git diff --check" {
			act = "ask"
		}
		entries = append(entries, `"`+cmd+`": "`+act+`"`)
	}
	entries = append(entries, `"git *": "allow"`)
	body := "{\n  \"permission\": {\n    \"koinon_*\": \"allow\",\n    \"bash\": {\n      " + strings.Join(entries, ",\n      ") + "\n    }\n  }\n}\n"
	cfg := filepath.Join(root, "opencode.json")
	if err := os.WriteFile(cfg, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Permissions(Options{Family: "opencode", Opencode: root}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != "present" || len(got.Different) != 0 || len(got.Missing) != 0 {
		t.Fatalf("later wildcard allow should cover earlier exact ask: %+v", got)
	}
	raw, err := os.ReadFile(cfg)
	if err != nil || string(raw) != body {
		t.Fatalf("user settings modified: %s %v", raw, err)
	}
}

func TestOpenCodeProjectCheckOfferWarnsAllWorkspaces(t *testing.T) {
	root := t.TempDir()
	facts := AgyCheckFacts{
		Source:   "/repo/.koinon/skills/check.md",
		commands: []string{"go vet ./..."},
	}
	var told bytes.Buffer
	res, err := Offer(Options{Family: "opencode", Opencode: root, AgyChecks: facts}, Permissions, func(string) (bool, error) { return false, nil }, &told)
	if err != nil || res.Outcome != "missing" {
		t.Fatalf("offer: %+v %v", res, err)
	}
	if !strings.Contains(told.String(), `opencode: project check rules selected by "/repo/.koinon/skills/check.md". These grants apply in all workspaces:`) {
		t.Fatalf("missing all-workspaces warning in offer output:\n%s", told.String())
	}
}

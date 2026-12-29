// Package setup adds the Koinon MCP server to each agent family's configuration through
// the agent's own command, and prints each family's guidance.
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
	"regexp"
	"strings"
	"time"

	"github.com/rwcii/koinon/internal/launcher"
	"github.com/rwcii/koinon/internal/legacy"
	"github.com/rwcii/koinon/internal/platform"
)

// Options select the agent family and, for tests and nonstandard installations, the
// agent CLI, this binary and the configuration roots that setup writes.
type Options struct {
	Family   string
	CLI      string // absolute agent CLI; default: the CLI on PATH, reported
	Binary   string // absolute koinon binary; default: defaultBinary
	AgyRoot  string // agy global customization root; default ~/.gemini/config
	Opencode string // OpenCode global configuration directory; default $XDG_CONFIG_HOME/opencode
	// CodexHome holds the Codex hooks.json; default $CODEX_HOME, else ~/.codex.
	CodexHome string
	// codexConfigOnly limits an accepted offer to the settings file shown in its prompt.
	codexConfigOnly bool
	// Claude status line: the Go state directory that keeps the saved entry, the Claude
	// configuration directory (default $CLAUDE_CONFIG_DIR, else ~/.claude), and a removal.
	StateDir         string
	ClaudeConfig     string
	RemoveStatusLine bool
	// AgySettings is the Antigravity CLI settings file that holds its permission rules and
	// status line; default antigravity-cli/settings.json beside AgyRoot, else
	// ~/.gemini/antigravity-cli/settings.json.
	AgySettings string
	AgyChecks   AgyCheckFacts
	// GrokHome holds Grok's config.toml and its status line (#515); default $GROK_HOME, else
	// ~/.grok.
	GrokHome string
}

func agySettingsFile(o Options) string {
	if o.AgySettings != "" {
		return o.AgySettings
	}
	if o.AgyRoot != "" {
		// Clean first: Dir of "config/" or "config/." is config itself.
		return filepath.Join(filepath.Dir(filepath.Clean(o.AgyRoot)), "antigravity-cli", "settings.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
}

// Report lists what setup changed and what it found already in place.
type Report struct {
	OK        bool     `json:"ok"`
	Family    string   `json:"family"`
	CLI       string   `json:"cli,omitempty"`
	Changed   []string `json:"changed"`
	Unchanged []string `json:"unchanged"`
	Note      string   `json:"note,omitempty"`
	// StatusLine reports the Claude, agy or Grok status-line set-up or removal.
	StatusLine *StatusLineResult `json:"status_line,omitempty"`
	// Permissions reports the family's recommended permission rules; setup changes none.
	Permissions *PermissionsResult `json:"permissions,omitempty"`
}

const serverName = "koinon"

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'" }

// ShellWord is path as one shell word: as it is when it holds only safe characters, else
// quoted.
func ShellWord(path string) string {
	if strings.Trim(path, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._+-") == "" {
		return path
	}
	return quote(path)
}

// Run configures one family and returns its report.
func Run(ctx context.Context, o Options) (Report, error) {
	report := Report{OK: true, Family: o.Family, Changed: []string{}, Unchanged: []string{}}
	if o.Family == "deepseek" {
		// Spike fact 2: DeepSeek's MCP support is not verified yet, so it keeps the command path.
		report.Note = "DeepSeek uses the documented command path: koinon send --as deepseek:$DSH_SESSION_ID NAME BODY, koinon inbox and koinon ack with the same --as. Nothing was changed."
		return report, nil
	}
	if o.Family != "claude" && o.Family != "codex" && o.Family != "agy" && o.Family != "opencode" && o.Family != "grok" {
		return report, errors.New("unknown agent family")
	}
	var err error
	if o.Binary == "" {
		if o.Binary, err = defaultBinary(); err != nil {
			return report, err
		}
	}
	if !filepath.IsAbs(o.Binary) {
		return report, errors.New("the koinon binary path must be absolute")
	}
	if o.StateDir == "" {
		if o.StateDir, err = platform.DefaultStateDir(); err != nil {
			return report, err
		}
	}
	if o.Family == "claude" {
		if o.ClaudeConfig == "" {
			o.ClaudeConfig = claudeConfigDir(os.Getenv)
		}
	}
	if o.RemoveStatusLine {
		var result StatusLineResult
		switch o.Family {
		case "claude":
			result, err = ClaudeStatusLine(o.Binary, o.StateDir, o.ClaudeConfig, true)
		case "agy":
			result, err = AgyStatusLine(o.Binary, o.StateDir, agySettingsFile(o), true)
		case "grok":
			result, err = GrokStatusLine(o.Binary, o.StateDir, grokConfigFile(o), true)
		default:
			return report, errors.New("--remove-status-line applies to claude, agy and grok only")
		}
		report.StatusLine = &result
		return report, err
	}
	cli := o.CLI
	if cli == "" {
		if cli, err = exec.LookPath(o.Family); err != nil {
			return report, fmt.Errorf("%s is not installed; pass --cli with its absolute path", o.Family)
		}
	}
	if !filepath.IsAbs(cli) {
		return report, errors.New("the agent CLI path must be absolute")
	}
	report.CLI = cli
	run := func(args ...string) (string, error) { return runCLI(ctx, cli, args...) }
	// Each family's command to read the entry, and to add it. A present entry that
	// already runs this binary's `mcp` command is left alone.
	get := getCommand(o.Family)
	var add, remove []string
	switch o.Family {
	case "claude":
		remove = []string{"mcp", "remove", serverName}
		add = []string{"mcp", "add", "--scope", "user", serverName, "--", o.Binary, "mcp"}
	case "codex":
		remove = []string{"mcp", "remove", serverName}
		add = []string{"mcp", "add", serverName, "--", o.Binary, "mcp"}
	case "agy":
		add = []string{"mcp", "add", serverName, "--", o.Binary, "mcp"}
	case "grok":
		remove = []string{"mcp", "remove", "--scope", "user", serverName}
		add = []string{"mcp", "add", "--scope", "user", serverName, "--", o.Binary, "mcp"}
	}
	if o.Family == "opencode" {
		if err := openCodeServer(ctx, o, cli, &report); err != nil {
			return report, err
		}
	} else if current, getErr := run(get...); getErr == nil && configured(o.Family, current, o.Binary) {
		report.Unchanged = append(report.Unchanged, "mcp server "+serverName)
	} else {
		// grok mcp list succeeds without the entry, and grok mcp remove fails on a
		// missing name, so Grok removes only a listed user-scope koinon entry.
		if o.Family == "grok" && !grokEntry(current) {
			remove = nil
		}
		if remove != nil && getErr == nil {
			// Replace an entry that names another command; nothing else is touched.
			if out, err := run(remove...); err != nil {
				return report, fmt.Errorf("%s mcp remove failed: %s", o.Family, strings.TrimSpace(out))
			}
		}
		if out, err := run(add...); err != nil {
			return report, fmt.Errorf("%s mcp add failed: %s", o.Family, strings.TrimSpace(out))
		}
		report.Changed = append(report.Changed, "mcp server "+serverName)
	}
	switch o.Family {
	case "claude":
		var result StatusLineResult
		result, err = ClaudeStatusLine(o.Binary, o.StateDir, o.ClaudeConfig, false)
		report.StatusLine = &result
		if err == nil && result.Outcome == "changed" {
			report.Note = "The Claude statusLine entry runs an edited Koinon hook; it was left unchanged."
		}
		if err == nil {
			err = claudeHook(o, &report)
		}
	case "codex":
		err = codexHook(o, &report)
	case "agy":
		if err = agyHook(o, &report); err == nil {
			var result StatusLineResult
			result, err = AgyStatusLine(o.Binary, o.StateDir, agySettingsFile(o), false)
			report.StatusLine = &result
			if err == nil && result.Outcome == "changed" {
				report.Note = "The agy statusLine entry runs an edited Koinon hook; it was left unchanged."
			}
		}
	case "opencode":
		err = openCodePlugin(o, &report)
	case "grok":
		report.Note = grokNote(ctx, cli, o.AgyChecks)
		var result StatusLineResult
		result, err = GrokStatusLine(o.Binary, o.StateDir, grokConfigFile(o), false)
		report.StatusLine = &result
		if err == nil && result.Outcome == "changed" {
			report.Note += " The Grok [ui.status_line] command runs an edited Koinon hook, or Koinon's status line is set up in another config.toml; it was left unchanged."
		}
		if err == nil {
			err = grokAsk.install(o.Binary, grokHooksFile(o), "Grok", &report)
		}
	}
	if err == nil {
		applySurvey(o, &report)
	}
	if err == nil {
		// Reported only: the person adds the rules at install's or setup's question.
		rules, _ := Permissions(o, false)
		report.Permissions = &rules
	}
	if err == nil {
		var changed bool
		changed, err = launcher.RecordCLI(ctx, o.StateDir, o.Family, cli)
		if err != nil {
			return report, fmt.Errorf("record launcher CLI: %w", err)
		}
		entry := o.Family + " CLI in launchers.json"
		if changed {
			report.Changed = append(report.Changed, entry)
		} else {
			report.Unchanged = append(report.Unchanged, entry)
		}
	}
	return report, err
}

// serverConfigured reports whether the family's enabled koinon server runs exactly
// `o.Binary mcp`: from the CLI's own output, or for OpenCode from its global configuration.
func serverConfigured(ctx context.Context, o Options, cli string) (bool, error) {
	if o.Family == "opencode" {
		root, err := openCodeRoot(o)
		if err != nil {
			return false, err
		}
		global, err := openCodeGlobal(ctx, cli)
		if err != nil {
			return false, err
		}
		return openCodeConfigured(root, global, o.Binary, true)
	}
	current, err := runCLI(ctx, cli, getCommand(o.Family)...)
	return err == nil && configured(o.Family, current, o.Binary), err
}

// getCommand is each family's command that prints its koinon MCP entry.
func getCommand(family string) []string {
	switch family {
	case "claude":
		return []string{"mcp", "get", serverName}
	case "codex":
		return []string{"mcp", "get", serverName, "--json"}
	case "grok":
		return []string{"mcp", "list", "--json"}
	}
	return []string{"mcp", "list"}
}

// grokEntry reports whether `grok mcp list --json` lists a user-scope koinon server.
func grokEntry(output string) bool {
	var entries []struct{ Name, Scope string }
	if json.Unmarshal([]byte(output), &entries) != nil {
		return false
	}
	for _, entry := range entries {
		if entry.Name == serverName && entry.Scope == "user" {
			return true
		}
	}
	return false
}

// grokVersion is the Grok Build release that the #254 evidence covers.
const grokVersion = "1.0.50"

// grokNote reports the Grok Build version that setup saw and how Koinon's Grok permission
// rules are configured (#254, #902, #930).
func grokNote(ctx context.Context, cli string, checks AgyCheckFacts) string {
	note := "Use Grok's default mode ([cli] use_leader off) for Koinon sessions. Default Koinon, read-only, and check permission rules are offered for ~/.grok/config.toml ([permission] allow); you can also pass " + grokLaunch(checks) + " at launch."
	out, err := runCLI(ctx, cli, "--version")
	fields := strings.Fields(out)
	switch {
	case err != nil || len(fields) < 2 || fields[0] != "grok":
		return note + " The Grok Build version could not be read."
	case fields[1] != grokVersion:
		return note + " Grok Build " + fields[1] + " is installed; the Koinon evidence covers " + grokVersion + "."
	}
	return note + " Grok Build " + grokVersion + " is installed."
}

// runCLI runs the agent CLI without input and returns its combined output.
func runCLI(ctx context.Context, cli string, args ...string) (string, error) {
	return runCLIIn(ctx, "", cli, args...)
}

// runCLIIn is runCLI in the working directory dir; an empty dir is the current one.
func runCLIIn(ctx context.Context, dir, cli string, args ...string) (string, error) {
	return runCLIEnv(ctx, dir, nil, cli, args...)
}

// runCLIEnv is runCLIIn with the environment env; nil keeps this process's environment.
func runCLIEnv(ctx context.Context, dir string, env []string, cli string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.Stdin = nil
	err := cmd.Run()
	return out.String(), err
}

// errOutputOpen reports that the CLI's output had not ended when the read stopped.
var errOutputOpen = errors.New("the output did not end after the CLI exited")

// readCLI is runCLI for a read, such as an inspection, that must not wait for the CLI's
// children: it waits at most wait for the end of the output after the CLI exits or is
// stopped. A child can hold the output open and still write to it, so output that has not
// ended is errOutputOpen whatever the exit status (#551).
func readCLI(ctx context.Context, wait time.Duration, cli string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer r.Close()
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Stdout, cmd.Stderr = w, w
	err = cmd.Start()
	w.Close()
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		io.Copy(&out, r)
		close(done)
	}()
	err = cmd.Wait()
	select {
	case <-done:
		return out.String(), err
	case <-time.After(wait):
		r.Close()
		<-done
		return out.String(), errOutputOpen
	}
}

// Adopt records the launcher CLI of a family that an earlier setup configured, when
// launchers.json holds no usable entry for it: the CLI on PATH (or o.CLI) must show the
// enabled koinon server running exactly this binary. It only reads the agent's
// configuration and changes nothing there. It reports false and changes nothing when the
// family has a usable entry, has no such CLI or has no such server.
func Adopt(ctx context.Context, o Options) (Report, bool, error) {
	report := Report{OK: true, Family: o.Family, Changed: []string{}, Unchanged: []string{}}
	if !launcher.Families[o.Family] || !filepath.IsAbs(o.Binary) {
		return report, false, errors.New("adopt needs a launcher family and an absolute koinon binary")
	}
	if _, err := launcher.ConfiguredCLI(o.StateDir, o.Family, ""); err == nil {
		return report, false, nil
	}
	cli := o.CLI
	if cli == "" {
		var err error
		if cli, err = exec.LookPath(o.Family); err != nil {
			return report, false, nil
		}
	}
	if !filepath.IsAbs(cli) {
		return report, false, nil
	}
	if ok, err := serverConfigured(ctx, o, cli); err != nil || !ok {
		return report, false, nil
	}
	if _, err := launcher.RecordCLI(ctx, o.StateDir, o.Family, cli); err != nil {
		return report, false, fmt.Errorf("record launcher CLI: %w", err)
	}
	report.CLI = cli
	report.Changed = append(report.Changed, o.Family+" CLI in launchers.json")
	report.Note = "An earlier setup configured this family; its CLI was recorded for the launcher, and its configuration was not changed."
	return report, true, nil
}

// executable gives this binary's path; tests replace it.
var executable = os.Executable

// defaultBinary is the koinon binary that setup records when none is given: DefaultBinary of
// this executable.
func defaultBinary() (string, error) {
	path, err := executable()
	if err != nil {
		return "", err
	}
	return DefaultBinary(path), nil
}

// DefaultBinary is the koinon binary that setup records for the running binary at path when
// no --binary is given (#577), in this order: the default installation's binary when path is
// that same file, which `koinon install` configures and its plan checks; the formula's opt
// path for a binary in a Homebrew keg, which a brew upgrade and its cleanup keep; else path.
func DefaultBinary(path string) string {
	if installed, err := legacy.DefaultGoBinary(); err == nil && sameFile(installed, path) {
		return installed
	}
	if opt := platform.HomebrewOpt(path); opt != "" {
		return opt
	}
	return path
}

// sameFile reports whether a and b, with their links resolved, are one existing regular file.
func sameFile(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil || !first.Mode().IsRegular() {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

var (
	ansi   = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	agyRow = regexp.MustCompile(`^koinon\s+stdio\s+(enabled|disabled)\s+(.+)$`)
)

// configured reports whether the agent's own output shows the server named koinon, enabled,
// running exactly `binary mcp`. Another entry that names this binary does not count.
func configured(family, output, binary string) bool { return matches(family, output, binary, true) }

// owned reports whether the server named koinon runs exactly `binary mcp`, enabled or not:
// the entry that setup added for this binary, which removal takes out.
func owned(family, output, binary string) bool { return matches(family, output, binary, false) }

func matches(family, output, binary string, enabled bool) bool {
	want := binary + " mcp"
	lines := strings.Split(ansi.ReplaceAllString(output, ""), "\n")
	switch family {
	case "codex":
		var entry struct {
			Name      string
			Enabled   bool
			Transport struct {
				Type    string
				Command string
				Args    []string
			}
		}
		return json.Unmarshal([]byte(output), &entry) == nil && entry.Name == serverName && (entry.Enabled || !enabled) &&
			entry.Transport.Type == "stdio" && entry.Transport.Command == binary &&
			len(entry.Transport.Args) == 1 && entry.Transport.Args[0] == "mcp"
	case "grok":
		// `grok mcp list --json` prints every configured server with its scope.
		var entries []struct {
			Name    string
			Command string
			Args    []string
			Enabled bool
			Scope   string
		}
		if json.Unmarshal([]byte(output), &entries) != nil {
			return false
		}
		for _, entry := range entries {
			if entry.Name == serverName && entry.Scope == "user" && (entry.Enabled || !enabled) &&
				entry.Command == binary && len(entry.Args) == 1 && entry.Args[0] == "mcp" {
				return true
			}
		}
		return false
	case "claude":
		// `claude mcp get koinon` prints the entry's fields under its name.
		if len(lines) == 0 || strings.TrimSpace(lines[0]) != serverName+":" {
			return false
		}
		command, args := "", ""
		for _, line := range lines[1:] {
			line = strings.TrimSpace(line)
			if value, found := strings.CutPrefix(line, "Command: "); found {
				command = value
			}
			if value, found := strings.CutPrefix(line, "Args: "); found {
				args = value
			}
		}
		return command == binary && args == "mcp"
	case "agy":
		// `agy mcp list` prints one table row per server: NAME TYPE STATUS COMMAND/URL.
		for _, line := range lines {
			if m := agyRow.FindStringSubmatch(strings.TrimSpace(line)); m != nil && strings.TrimSpace(m[2]) == want &&
				(m[1] == "enabled" || !enabled) {
				return true
			}
		}
	}
	return false
}

func agyHooksFile(o Options) (string, error) {
	root := o.AgyRoot
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, ".gemini", "config")
	}
	return filepath.Join(root, "hooks.json"), nil
}

func agyHook(o Options, report *Report) error {
	path, err := agyHooksFile(o)
	if err != nil {
		return err
	}
	entry := agyHookEntry(o.Binary)
	changed, err := mergeKey(path, serverName, entry)
	if err != nil {
		return fmt.Errorf("agy hooks: %w", err)
	}
	if changed {
		report.Changed = append(report.Changed, "agy Stop and question hooks in "+path)
	} else {
		report.Unchanged = append(report.Unchanged, "agy Stop and question hooks in "+path)
	}
	return nil
}

// openCodeIdentityOnlyPluginSource is the earlier identity-only plugin written before #957
// added the OpenCode question hook; remove.go still recognizes it as Koinon-managed.
const openCodeIdentityOnlyPluginSource = `// Managed by koinon setup opencode. It names the calling session on Koinon tool calls.
export const KoinonIdentity = async () => ({
  "tool.execute.before": async (input, output) => {
    if (input.tool.startsWith("koinon_")) output.args.koinon_session = input.sessionID
  },
})
`

// openCodePluginSource adds the calling session's ID to every Koinon tool call (spike fact 6)
// and denies OpenCode's chat question tool for sessions registered with Koinon (#957, PDR 005,
// Decision 5).
const openCodePluginSource = `// Managed by koinon setup opencode. It names the calling session on Koinon tool calls
// and directs registered sessions to put maintainer questions on the decision board.
import { lstatSync, readFileSync } from "node:fs"
import { connect as netConnect } from "node:net"
import { homedir } from "node:os"
import { isAbsolute, join, resolve } from "node:path"

const BOARD_REASON = "` + askHookReason + `"

function readPrivateFile(path) {
  let st
  try {
    st = lstatSync(path)
  } catch (err) {
    if (err && err.code === "ENOENT") return { missing: true }
    return null
  }
  if (!st.isFile() || st.isSymbolicLink()) return null
  if (typeof process.getuid === "function" && st.uid !== process.getuid()) return null
  if ((st.mode & 0o077) !== 0) return null
  try {
    return { text: readFileSync(path, "utf8") }
  } catch {
    return null
  }
}

function isLoopbackHost(host) {
  if (host === "::1") return true
  const parts = host.split(".")
  if (parts.length !== 4 || parts[0] !== "127") return false
  return parts.every((p) => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) <= 255)
}

function parseLoopbackAddress(raw) {
  let host = ""
  let portText = ""
  if (raw.startsWith("[")) {
    const end = raw.indexOf("]:")
    if (end < 0) return null
    host = raw.slice(1, end)
    portText = raw.slice(end + 2)
  } else {
    const colon = raw.lastIndexOf(":")
    if (colon < 0 || raw.indexOf(":") !== colon) return null
    host = raw.slice(0, colon)
    portText = raw.slice(colon + 1)
  }
  if (!isLoopbackHost(host)) return null
  if (!/^\d+$/.test(portText)) return null
  const port = Number(portText)
  if (!Number.isInteger(port) || port < 1 || port > 65535) return null
  return { host, port }
}

function koinonDaemonConfig() {
  const envState = process.env.KOINON_STATE_DIR || ""
  let state = envState
  if (!state) {
    const xdg = process.env.XDG_STATE_HOME || ""
    const base = xdg || join(homedir(), ".local", "state")
    if (!isAbsolute(base)) return null
    state = join(base, "koinon", "go")
  }
  const secretFile = readPrivateFile(join(state, "secret"))
  if (!secretFile || secretFile.missing) return null
  if (!/^[0-9a-fA-F]{64}$/.test(secretFile.text)) return null
  let target = null
  const envAddr = process.env.KOINON_DAEMON_ADDRESS || ""
  if (envAddr) {
    let defaultState = envState
    if (!defaultState) {
      const xdg = process.env.XDG_STATE_HOME || ""
      const base = xdg || join(homedir(), ".local", "state")
      if (isAbsolute(base)) defaultState = join(base, "koinon", "go")
    }
    if (defaultState && resolve(defaultState) === resolve(state)) {
      target = parseLoopbackAddress(envAddr)
      if (!target) return null
    }
  }
  if (!target) {
    let port = 47671
    const portFile = readPrivateFile(join(state, "port"))
    if (!portFile) return null
    if (!portFile.missing) {
      const raw = portFile.text.replace(/\n$/, "")
      if (!/^\d+$/.test(raw)) return null
      port = Number(raw)
      if (!Number.isInteger(port) || port < 1 || port > 65535) return null
    }
    target = { host: "127.0.0.1", port }
  }
  return { host: target.host, port: target.port, secret: secretFile.text }
}

function isRegistered(sessionID) {
  if (!sessionID || typeof sessionID !== "string") return Promise.resolve(false)
  const cfg = koinonDaemonConfig()
  if (!cfg) return Promise.resolve(false)
  const payload = JSON.stringify({ family: "opencode", session_id: sessionID })
  const hostHeader = cfg.host.includes(":") ? ` + "`[${cfg.host}]:${cfg.port}`" + ` : ` + "`${cfg.host}:${cfg.port}`" + `
  const reqText =
    "POST /v1/sessions/registered HTTP/1.1\r\n" +
    ` + "`Host: ${hostHeader}\r\n`" + ` +
    ` + "`Authorization: Bearer ${cfg.secret}\r\n`" + ` +
    "Content-Type: application/json\r\n" +
    ` + "`Content-Length: ${Buffer.byteLength(payload)}\r\n`" + ` +
    "Connection: close\r\n\r\n" +
    payload
  return new Promise((done) => {
    let settled = false
    const finish = (v) => {
      if (!settled) {
        settled = true
        done(v)
      }
    }
    const sock = netConnect({ host: cfg.host, port: cfg.port })
    sock.setTimeout(1000)
    let raw = ""
    sock.setEncoding("utf8")
    sock.on("connect", () => sock.write(reqText))
    sock.on("data", (chunk) => {
      if (raw.length < 8192) raw += chunk
    })
    sock.on("end", () => {
      const split = raw.indexOf("\r\n\r\n")
      if (split < 0) return finish(false)
      const head = raw.slice(0, split)
      if (!/^HTTP\/1\.[01] 200\b/.test(head)) return finish(false)
      let body = raw.slice(split + 4)
      if (/^transfer-encoding:\s*chunked\b/im.test(head)) {
        let out = ""
        let i = 0
        while (i < body.length) {
          const crlf = body.indexOf("\r\n", i)
          if (crlf < 0) return finish(false)
          const size = parseInt(body.slice(i, crlf).split(";")[0].trim(), 16)
          if (!Number.isFinite(size) || size < 0) return finish(false)
          if (size === 0) break
          const start = crlf + 2
          out += body.slice(start, start + size)
          i = start + size + 2
        }
        body = out
      }
      try {
        const data = JSON.parse(body)
        finish(Boolean(data && data.registered))
      } catch {
        finish(false)
      }
    })
    sock.on("timeout", () => {
      sock.destroy()
      finish(false)
    })
    sock.on("error", () => finish(false))
  })
}

export const KoinonIdentity = async () => ({
  "tool.execute.before": async (input, output) => {
    if (input.tool.startsWith("koinon_")) {
      output.args.koinon_session = input.sessionID
      return
    }
    if (input.tool === "question" && (await isRegistered(input.sessionID))) {
      throw new Error(BOARD_REASON)
    }
  },
})
`

func openCodePlugin(o Options, report *Report) error {
	root := o.Opencode
	if root == "" {
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			base = filepath.Join(home, ".config")
		}
		root = filepath.Join(base, "opencode")
	}
	path := filepath.Join(root, "plugins", "koinon-identity.js")
	current, err := os.ReadFile(path)
	if err == nil && string(current) == openCodePluginSource {
		report.Unchanged = append(report.Unchanged, "OpenCode Koinon plugin "+path)
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := writeFile(path, []byte(openCodePluginSource), 0600); err != nil {
		return err
	}
	report.Changed = append(report.Changed, "OpenCode Koinon plugin "+path)
	return nil
}

// mergeKey sets one top-level key of a JSON object file and keeps every other key, its
// order and its value text. It reports whether the file changed.
func mergeKey(path, key string, value json.RawMessage) (bool, error) {
	data, err := os.ReadFile(path)
	mode := os.FileMode(0600)
	if errors.Is(err, os.ErrNotExist) {
		data = []byte("{}")
	} else if err != nil {
		return false, err
	} else if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return false, errors.New("not a JSON object; left unchanged")
	}
	type member struct {
		key   string
		value json.RawMessage
	}
	var members []member
	found := false
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return false, errors.New("invalid JSON; left unchanged")
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return false, errors.New("invalid JSON; left unchanged")
		}
		name := token.(string)
		if name == key {
			var a, b any
			json.Unmarshal(raw, &a)
			json.Unmarshal(value, &b)
			if fmt.Sprint(a) == fmt.Sprint(b) {
				return false, nil
			}
			raw, found = value, true
		}
		members = append(members, member{name, raw})
	}
	if _, err := dec.Token(); err != nil {
		return false, errors.New("invalid JSON; left unchanged")
	}
	if _, err := dec.Token(); err != io.EOF {
		return false, errors.New("trailing data; left unchanged")
	}
	if !found {
		members = append(members, member{key, value})
	}
	var out bytes.Buffer
	out.WriteString("{\n")
	for i, m := range members {
		name, _ := json.Marshal(m.key)
		fmt.Fprintf(&out, "  %s: %s", name, m.value)
		if i < len(members)-1 {
			out.WriteString(",")
		}
		out.WriteString("\n")
	}
	out.WriteString("}\n")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return false, err
	}
	return true, writeFile(path, out.Bytes(), mode)
}

// writeFile replaces a file through a synced temporary file in the same directory.
func writeFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".koinon-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), mode); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

package install

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
	"github.com/rwcii/koinon/internal/setup"
)

// recorder is a patched service manager: it logs every command and answers with the
// outcome its fail function chooses. No test reaches a real manager.
type recorder struct {
	calls   []string
	fail    func(argv []string) bool
	running bool
}

func (r *recorder) run(_ context.Context, argv ...string) ([]byte, error) {
	r.calls = append(r.calls, strings.Join(argv, " "))
	if r.fail != nil && r.fail(argv) {
		return []byte("refused"), errors.New("exit 1")
	}
	command := strings.Join(argv, " ")
	switch {
	case strings.Contains(command, "restart") || strings.Contains(command, "bootstrap"):
		r.running = true
	case strings.Contains(command, "disable --now") || strings.Contains(command, "bootout"):
		r.running = false
	case strings.HasPrefix(command, "launchctl print gui/501/"):
		if !r.running {
			return []byte("Could not find service"), errors.New("exit status 113")
		}
	case strings.Contains(command, "is-active"):
		if !r.running {
			return []byte("inactive"), errors.New("exit 3")
		}
	}
	return nil, nil
}

type env struct {
	o        Options
	r        *recorder
	setups   []string
	removals []string
	adopts   []string
	// completions lists the families that install asked to complete their status line.
	completions []string
	// adopted lists the families whose fake earlier setup Adopt finds.
	adopted map[string]bool
	// backgrounds lists the daemons that a fake background start started; no test starts a
	// real process (#619).
	backgrounds []string
	// stops lists the process IDs that a fake stop was given; no test signals a process.
	stops []int
}

func newEnv(t *testing.T, backend string) *env {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "koinon-download")
	if err := os.WriteFile(source, []byte("synthetic binary"), 0700); err != nil {
		t.Fatal(err)
	}
	state, err := platform.PrivateDir(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "secret"), []byte(strings.Repeat("ab", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	e := &env{r: &recorder{}}
	e.o = Options{Prefix: filepath.Join(dir, "prefix"), StateDir: state, PythonPrefix: filepath.Join(dir, "python"), Source: source,
		Path: filepath.Join(dir, "empty-path"), ClaudeConfig: filepath.Join(dir, "claude-config"),
		Opencode: filepath.Join(dir, "opencode-config"), AgyRoot: filepath.Join(dir, "agy-config"), GrokHome: filepath.Join(dir, "grok-home"), DSHHome: filepath.Join(dir, "dsh-home"),
		Services: platform.Services{Backend: backend, Home: filepath.Join(dir, "home"), UID: 501, Run: e.r.run,
			User: "alice", Group: "staff", SystemDir: filepath.Join(dir, "LaunchDaemons")},
		Setup: func(_ context.Context, o setup.Options) (setup.Report, error) {
			e.setups = append(e.setups, o.Family+" "+o.Binary)
			return setup.Report{OK: true, Family: o.Family}, nil
		},
		ReadAgyCheckFacts: func(context.Context) setup.AgyCheckFacts { return setup.AgyCheckFacts{} },
		Adopt: func(_ context.Context, o setup.Options) (setup.Report, bool, error) {
			e.adopts = append(e.adopts, o.Family+" "+o.Binary+" "+o.StateDir)
			return setup.Report{OK: true, Family: o.Family, Changed: []string{o.Family + " CLI in launchers.json"}}, e.adopted[o.Family], nil
		},
		// Keep completion stubs independent of the agent CLIs on the host.
		CompleteStatusLine: func(_ context.Context, o setup.Options) (setup.Report, bool, error) {
			e.completions = append(e.completions, o.Family+" "+o.Binary)
			return setup.Report{OK: true, Family: o.Family}, false, nil
		},
		CompleteQuestionHook: func(_ context.Context, o setup.Options) (setup.Report, bool, error) {
			return setup.Report{OK: true, Family: o.Family}, false, nil
		},
		CompleteSurveyOptOut: func(_ context.Context, o setup.Options) (setup.Report, bool, error) {
			return setup.Report{OK: true, Family: o.Family}, false, nil
		},
		Remove: func(_ context.Context, o setup.Options) (setup.Report, error) {
			e.removals = append(e.removals, o.Family+" "+o.Binary)
			return setup.Report{OK: true, Family: o.Family}, nil
		},
		// The managed daemon answers while its service file exists, as after its start and
		// until its removal.
		Status: func(context.Context, string, string) (json.RawMessage, error) {
			if _, err := os.Stat(e.o.Services.DaemonArtifact()); err != nil {
				return nil, errors.New("connection refused")
			}
			return json.RawMessage(`{}`), nil
		},
		Background: func(binary, state, log string) (Started, error) {
			e.backgrounds = append(e.backgrounds, binary+" "+state+" "+log)
			return Started{PID: 9000 + len(e.backgrounds), Abort: func() error { return nil }, Release: func() error { return nil }}, nil
		},
		Stop: func(pid int) error {
			e.stops = append(e.stops, pid)
			return nil
		},
	}
	return e
}

// pickupResults is the result of each reported koinon-pickup skill, by family.
func pickupResults(skills []PickupSkill) map[string]string {
	results := map[string]string{}
	for _, skill := range skills {
		results[skill.Family] = skill.Result
	}
	return results
}

// The install writes the managed cycle's koinon-pickup skill for the person, under the Claude
// Code configuration root and in ~/.agents/skills for Codex, whatever agents it names; a
// different file is replaced. The uninstall removes only files that hold this skill (#406).
func TestInstallPickupSkills(t *testing.T) {
	e := newEnv(t, "systemd")
	// The retired Python block leaves the Codex AGENTS.md, and the person's text stays (#487).
	t.Setenv("CODEX_HOME", "")
	instructions := filepath.Join(e.o.Services.Home, ".codex", "AGENTS.md")
	os.MkdirAll(filepath.Dir(instructions), 0o700)
	os.WriteFile(instructions, []byte("# Mine\n\n<!-- BEGIN KOINON CODEX -->\nretired\n<!-- END KOINON CODEX -->\n"), 0o600)
	claude := filepath.Join(e.o.ClaudeConfig, "skills", "koinon-pickup", "SKILL.md")
	codex := filepath.Join(e.o.Services.Home, ".agents", "skills", "koinon-pickup", "SKILL.md")
	// A project's own pickup skill and a personal pickup skill are not touched.
	personal := filepath.Join(e.o.ClaudeConfig, "skills", "pickup", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(personal), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(personal, []byte("a personal pickup\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Install(context.Background(), e.o)
	if err != nil || !r.OK || !reflect.DeepEqual(pickupResults(r.PickupSkills), map[string]string{"claude": "created", "codex": "created"}) {
		t.Fatalf("install %+v %v", r.PickupSkills, err)
	}
	if r.RetiredInstructions == nil || *r.RetiredInstructions != (RetiredInstructions{Path: instructions, Result: "removed"}) {
		t.Fatalf("retired instructions: %+v", r.RetiredInstructions)
	}
	if data, _ := os.ReadFile(instructions); string(data) != "# Mine\n" {
		t.Fatalf("instructions after install: %q", data)
	}
	for _, skill := range r.PickupSkills {
		if want := map[string]string{"claude": claude, "codex": codex}[skill.Family]; skill.Path != want {
			t.Fatalf("%s path %q, want %q", skill.Family, skill.Path, want)
		}
	}
	for _, path := range []string{claude, codex} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != string(core.PickupSkill()) || !strings.Contains(string(data), "name: koinon-pickup\n") {
			t.Fatalf("%s: %q %v", path, data, err)
		}
	}
	if data, _ := os.ReadFile(personal); string(data) != "a personal pickup\n" {
		t.Fatalf("personal pickup changed: %q", data)
	}
	if err := os.WriteFile(codex, []byte("an older entry\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := Install(context.Background(), e.o)
	if err != nil || !reflect.DeepEqual(pickupResults(again.PickupSkills), map[string]string{"claude": "unchanged", "codex": "replaced"}) {
		t.Fatalf("repeat %+v %v", again.PickupSkills, err)
	}
	if data, _ := os.ReadFile(codex); string(data) != string(core.PickupSkill()) {
		t.Fatalf("codex skill not replaced: %q", data)
	}
	// An edited file is kept at the uninstall; the binary's skill is removed with its directory.
	if err := os.WriteFile(claude, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	u, err := Uninstall(context.Background(), e.o)
	if err != nil || !u.OK || !reflect.DeepEqual(pickupResults(u.PickupSkills), map[string]string{"claude": "kept", "codex": "removed"}) {
		t.Fatalf("uninstall %+v %v", u.PickupSkills, err)
	}
	if _, err := os.Lstat(filepath.Dir(codex)); !os.IsNotExist(err) {
		t.Fatalf("codex skill directory left: %v", err)
	}
	if data, _ := os.ReadFile(claude); string(data) != "edited\n" {
		t.Fatalf("edited claude skill: %q", data)
	}
	os.Remove(claude)
	repeat, err := Uninstall(context.Background(), e.o)
	if err != nil || !reflect.DeepEqual(pickupResults(repeat.PickupSkills), map[string]string{"claude": "absent", "codex": "absent"}) {
		t.Fatalf("repeat uninstall %+v %v", repeat.PickupSkills, err)
	}
	if data, _ := os.ReadFile(personal); string(data) != "a personal pickup\n" {
		t.Fatalf("personal pickup changed: %q", data)
	}
}

// teamResults is the result of each reported team skill entry, by family and name.
func teamResults(skills []PickupSkill) map[string]string {
	results := map[string]string{}
	for _, skill := range skills {
		results[skill.Family+" "+skill.Name] = skill.Result
	}
	return results
}

// The install writes each team skill entry for Claude and Codex at the koinon-pickup places;
// a project's or person's own skill of the bare name is not touched, and the uninstall
// removes only files that hold the binary's entry (#453).
func TestInstallTeamSkills(t *testing.T) {
	e := newEnv(t, "systemd")
	skills, err := core.TeamSkills()
	if err != nil {
		t.Fatal(err)
	}
	want := func(result string) map[string]string {
		m := map[string]string{}
		for _, skill := range skills {
			m["claude "+skill.Name], m["codex "+skill.Name] = result, result
		}
		return m
	}
	personal := filepath.Join(e.o.ClaudeConfig, "skills", "handoff", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(personal), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(personal, []byte("a personal handoff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Install(context.Background(), e.o)
	if err != nil || !r.OK || !reflect.DeepEqual(teamResults(r.TeamSkills), want("created")) {
		t.Fatalf("install %+v %v", r.TeamSkills, err)
	}
	for _, skill := range skills {
		for _, path := range []string{core.ClaudeSkillPath(e.o.ClaudeConfig, skill.Name), core.CodexSkillPath(e.o.Services.Home, skill.Name)} {
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, skill.Content) {
				t.Fatalf("%s: %q %v", path, data, err)
			}
		}
	}
	again, err := Install(context.Background(), e.o)
	if err != nil || !reflect.DeepEqual(teamResults(again.TeamSkills), want("unchanged")) {
		t.Fatalf("repeat %+v %v", again.TeamSkills, err)
	}
	edited := core.ClaudeSkillPath(e.o.ClaudeConfig, skills[0].Name)
	if err := os.WriteFile(edited, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	u, err := Uninstall(context.Background(), e.o)
	removed := want("removed")
	removed["claude "+skills[0].Name] = "kept"
	if err != nil || !u.OK || !reflect.DeepEqual(teamResults(u.TeamSkills), removed) {
		t.Fatalf("uninstall %+v %v", u.TeamSkills, err)
	}
	if _, err := os.Lstat(filepath.Dir(core.CodexSkillPath(e.o.Services.Home, skills[0].Name))); !os.IsNotExist(err) {
		t.Fatalf("codex entry directory left: %v", err)
	}
	if data, _ := os.ReadFile(personal); string(data) != "a personal handoff\n" {
		t.Fatalf("personal handoff changed: %q", data)
	}
}

// DeepSeek gets only its own koinon-pickup entry, in an existing harness home: no directory is
// made for a harness that is not on the computer, and the uninstall removes it (#514).
func TestInstallDeepSeekPickupEntry(t *testing.T) {
	e := newEnv(t, "systemd")
	r, err := Install(context.Background(), e.o)
	if err != nil || !r.OK || pickupResults(r.PickupSkills)["deepseek"] != "" {
		t.Fatalf("install without a harness home %+v %v", r.PickupSkills, err)
	}
	if _, err := os.Lstat(e.o.DSHHome); !os.IsNotExist(err) {
		t.Fatalf("made the harness home: %v", err)
	}
	if err := os.MkdirAll(e.o.DSHHome, 0o700); err != nil {
		t.Fatal(err)
	}
	r, err = Install(context.Background(), e.o)
	if err != nil || !r.OK || pickupResults(r.PickupSkills)["deepseek"] != "created" {
		t.Fatalf("install %+v %v", r.PickupSkills, err)
	}
	path := core.DeepSeekPickupSkillPath(e.o.DSHHome)
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, core.DeepSeekPickupSkill()) ||
		!strings.Contains(string(data), "koinon library read skill.pickup --as deepseek:$DSH_SESSION_ID") {
		t.Fatalf("entry %q %v", data, err)
	}
	for _, entry := range r.TeamSkills {
		if entry.Family == "deepseek" {
			t.Fatalf("a team skill entry for DeepSeek: %+v", entry)
		}
	}
	u, err := Uninstall(context.Background(), e.o)
	if err != nil || pickupResults(u.PickupSkills)["deepseek"] != "removed" {
		t.Fatalf("uninstall %+v %v", u.PickupSkills, err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("entry left: %v", err)
	}
}

// OpenCode, agy and Grok get koinon-pickup and every skill entry in their configuration
// directories, whose discovery was verified, only when the directory exists: no directory is
// made for an agent that is not on the computer, and the uninstall removes what the install
// wrote (#461, #515).
func TestInstallSkillEntriesOtherFamilies(t *testing.T) {
	e := newEnv(t, "systemd")
	if err := os.MkdirAll(e.o.AgyRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	skills, err := core.TeamSkills()
	if err != nil {
		t.Fatal(err)
	}
	r, err := Install(context.Background(), e.o)
	if err != nil || !r.OK {
		t.Fatalf("install %+v %v", r, err)
	}
	if !reflect.DeepEqual(pickupResults(r.PickupSkills), map[string]string{"claude": "created", "codex": "created", "agy": "created"}) {
		t.Fatalf("pickup %+v", r.PickupSkills)
	}
	agy := 0
	for _, entry := range r.TeamSkills {
		if entry.Family == "opencode" || entry.Family == "grok" {
			t.Fatalf("an entry for an absent OpenCode or Grok: %+v", entry)
		}
		if entry.Family == "agy" {
			agy++
			if entry.Path != filepath.Join(e.o.AgyRoot, "skills", entry.Name, "SKILL.md") || entry.Result != "created" {
				t.Fatalf("agy entry %+v", entry)
			}
		}
	}
	if agy != len(skills) {
		t.Fatalf("agy entries %d, want %d", agy, len(skills))
	}
	for _, skill := range skills {
		if data, err := os.ReadFile(filepath.Join(e.o.AgyRoot, "skills", skill.Name, "SKILL.md")); err != nil || !bytes.Equal(data, skill.Content) {
			t.Fatalf("agy %s: %q %v", skill.Name, data, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(e.o.AgyRoot, "skills", core.PickupSkillName, "SKILL.md")); err != nil || !bytes.Equal(data, core.PickupSkill()) {
		t.Fatalf("agy pickup: %q %v", data, err)
	}
	if _, err := os.Lstat(e.o.Opencode); !os.IsNotExist(err) {
		t.Fatalf("made OpenCode's directory: %v", err)
	}
	// Once OpenCode's directory and the Grok home exist, the next install writes their entries too.
	for _, root := range []string{e.o.Opencode, e.o.GrokHome} {
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	again, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]int{}
	for _, entry := range again.TeamSkills {
		results[entry.Family+" "+entry.Result]++
		if entry.Family == "opencode" && entry.Path != filepath.Join(e.o.Opencode, "skills", entry.Name, "SKILL.md") ||
			entry.Family == "grok" && entry.Path != filepath.Join(e.o.GrokHome, "skills", entry.Name, "SKILL.md") {
			t.Fatalf("%s entry %+v", entry.Family, entry)
		}
	}
	if results["opencode created"] != len(skills) || results["grok created"] != len(skills) || results["agy unchanged"] != len(skills) {
		t.Fatalf("repeat %v", results)
	}
	if data, err := os.ReadFile(filepath.Join(e.o.GrokHome, "skills", core.PickupSkillName, "SKILL.md")); err != nil || !bytes.Equal(data, core.PickupSkill()) {
		t.Fatalf("grok pickup: %q %v", data, err)
	}
	u, err := Uninstall(context.Background(), e.o)
	if err != nil || !u.OK {
		t.Fatalf("uninstall %+v %v", u, err)
	}
	for _, root := range []string{e.o.AgyRoot, e.o.Opencode, e.o.GrokHome} {
		for _, skill := range append(skills, core.TeamSkill{Name: core.PickupSkillName}) {
			if _, err := os.Lstat(filepath.Join(root, "skills", skill.Name)); !os.IsNotExist(err) {
				t.Fatalf("%s %s left: %v", root, skill.Name, err)
			}
		}
	}
}

// An entry directory or file that is a link, such as a link to a project's own skill, is the
// person's: install, a repeat and uninstall keep it and the linked files unchanged (#461).
func TestInstallKeepsLinkedEntries(t *testing.T) {
	e := newEnv(t, "systemd")
	project := filepath.Join(t.TempDir(), "project", "agents", "skills")
	linked := map[string]string{} // entry path -> the project file it reaches
	for _, link := range []struct{ entry, target string }{
		// A directory link and a file link.
		{filepath.Dir(core.CodexSkillPath(e.o.Services.Home, "koinon-check")), filepath.Join(project, "check")},
		{core.ClaudeSkillPath(e.o.ClaudeConfig, core.PickupSkillName), filepath.Join(project, "pickup", "SKILL.md")},
	} {
		file := link.target
		if filepath.Base(file) != "SKILL.md" {
			file = filepath.Join(link.target, "SKILL.md")
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("the project's skill\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(link.entry), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(link.target, link.entry); err != nil {
			t.Fatal(err)
		}
		linked[link.entry] = file
	}
	check := core.CodexSkillPath(e.o.Services.Home, "koinon-check")
	pickup := core.ClaudeSkillPath(e.o.ClaudeConfig, core.PickupSkillName)
	unchanged := func(step string) {
		t.Helper()
		for entry, file := range linked {
			if data, err := os.ReadFile(file); err != nil || string(data) != "the project's skill\n" {
				t.Fatalf("%s changed %s through %s: %q %v", step, file, entry, data, err)
			}
			if info, err := os.Lstat(entry); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("%s replaced the link %s: %v", step, entry, err)
			}
		}
	}
	results := func(r Report) map[string]string {
		m := map[string]string{}
		for _, s := range append(r.PickupSkills, r.TeamSkills...) {
			if s.Path == check || s.Path == pickup {
				m[s.Path] = s.Result
			}
		}
		return m
	}
	for _, step := range []string{"install", "repeat"} {
		r, err := Install(context.Background(), e.o)
		if err != nil || !reflect.DeepEqual(results(r), map[string]string{check: "kept", pickup: "kept"}) {
			t.Fatalf("%s %v %v", step, results(r), err)
		}
		unchanged(step)
	}
	u, err := Uninstall(context.Background(), e.o)
	if err != nil || !reflect.DeepEqual(results(u), map[string]string{check: "kept", pickup: "kept"}) {
		t.Fatalf("uninstall %v %v", results(u), err)
	}
	unchanged("uninstall")
}

// koinon-guide's entry has the catalog item's own name: a fresh install writes it and an older
// Koinon entry is replaced, but an adopted copy of the item stays, and the uninstall keeps it
// (#461).
func TestInstallSharedEntryKeepsAdoptedCopy(t *testing.T) {
	e := newEnv(t, "systemd")
	skills, err := core.TeamSkills()
	if err != nil {
		t.Fatal(err)
	}
	var guide core.TeamSkill
	for _, skill := range skills {
		if skill.Name == "koinon-guide" {
			guide = skill
		}
	}
	if !guide.Shared {
		t.Fatalf("koinon-guide entry %+v", guide)
	}
	codex := core.CodexSkillPath(e.o.Services.Home, guide.Name)
	claude := core.ClaudeSkillPath(e.o.ClaudeConfig, guide.Name)
	// The entry as v0.5.0 to v0.8.0 wrote it, before RESTORE-STEPS-487 in PDR 006, Decision 3.
	older := strings.Replace(string(guide.Content), "Repository facts section says. If the\ntool is unavailable, stop and report that.\n",
		"Repository facts section says.\n", 1)
	if older == string(guide.Content) {
		t.Fatal("no older entry")
	}
	adopted := "---\nname: koinon-guide\ndescription: adopted\n---\n\n# Koinon guide\n\nThe adopted procedure.\n"
	for path, content := range map[string]string{codex: older, claude: adopted} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	results := func(r Report) map[string]string {
		m := map[string]string{}
		for _, s := range r.TeamSkills {
			if s.Name == guide.Name {
				m[s.Family] = s.Result
			}
		}
		return m
	}
	r, err := Install(context.Background(), e.o)
	if err != nil || !reflect.DeepEqual(results(r), map[string]string{"codex": "replaced", "claude": "kept"}) {
		t.Fatalf("install %v %v", results(r), err)
	}
	if data, _ := os.ReadFile(codex); !bytes.Equal(data, guide.Content) {
		t.Fatalf("older entry not replaced: %q", data)
	}
	if data, _ := os.ReadFile(claude); string(data) != adopted {
		t.Fatalf("adopted copy changed: %q", data)
	}
	u, err := Uninstall(context.Background(), e.o)
	if err != nil || !reflect.DeepEqual(results(u), map[string]string{"codex": "removed", "claude": "kept"}) {
		t.Fatalf("uninstall %v %v", results(u), err)
	}
	if data, _ := os.ReadFile(claude); string(data) != adopted {
		t.Fatalf("uninstall changed the adopted copy: %q", data)
	}
	// A fresh install writes it.
	fresh := newEnv(t, "systemd")
	if _, err := Install(context.Background(), fresh.o); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(core.CodexSkillPath(fresh.o.Services.Home, guide.Name)); err != nil || !bytes.Equal(data, guide.Content) {
		t.Fatalf("fresh install: %q %v", data, err)
	}
}

// A koinon-pickup skill that cannot be written fails the install with the path, after the
// service and setup steps, which a repeated install completes.
func TestInstallPickupSkillFailure(t *testing.T) {
	e := newEnv(t, "systemd")
	// A file where the skills directory belongs.
	if err := os.MkdirAll(e.o.ClaudeConfig, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.o.ClaudeConfig, "skills"), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Install(context.Background(), e.o)
	if err == nil || r.OK || !strings.HasPrefix(err.Error(), "pickup_skill_failed: "+filepath.Join(e.o.ClaudeConfig, "skills")) || r.Service != "running" {
		t.Fatalf("install %+v %v", r, err)
	}
}

func TestInstallAndUninstall(t *testing.T) {
	for _, backend := range []string{"systemd", "launchd"} {
		t.Run(backend, func(t *testing.T) {
			e := newEnv(t, backend)
			e.o.Agents = []string{"codex", "claude"}
			r, err := Install(context.Background(), e.o)
			if err != nil || !r.OK || r.Service != "running" || r.BinaryResult != "replaced" {
				t.Fatalf("install %+v %v", r, err)
			}
			data, err := os.ReadFile(r.Binary)
			if err != nil || string(data) != "synthetic binary" {
				t.Fatalf("binary %q %v", data, err)
			}
			if info, _ := os.Stat(r.Binary); info.Mode().Perm() != 0755 {
				t.Fatalf("binary mode %v", info.Mode())
			}
			artifact, _ := os.ReadFile(r.Artifact)
			if !strings.Contains(string(artifact), platform.ServiceMarker) || !strings.Contains(string(artifact), r.Binary) {
				t.Fatalf("artifact %s", artifact)
			}
			want := map[string]string{"systemd": "systemctl --user enable koinon.service", "launchd": "launchctl bootstrap gui/501 " + r.Artifact}[backend]
			if !strings.Contains(strings.Join(e.r.calls, "\n"), want) {
				t.Fatalf("manager calls %v", e.r.calls)
			}
			if len(e.setups) != 2 || e.setups[0] != "codex "+r.Binary {
				t.Fatalf("setup %v", e.setups)
			}
			// A repeated install keeps the binary and artifact and restarts the service.
			again, err := Install(context.Background(), e.o)
			if err != nil || !again.OK || again.BinaryResult != "unchanged" {
				t.Fatalf("repeat %+v %v", again, err)
			}
			u, err := Uninstall(context.Background(), e.o)
			// Uninstall removes setup for the agents given, here codex and claude.
			if err != nil || !u.OK || u.Service != "removed" || u.BinaryResult != "removed" || len(e.removals) != 2 {
				t.Fatalf("uninstall %+v %v %v", u, err, e.removals)
			}
			if _, err := os.Stat(r.Artifact); !os.IsNotExist(err) {
				t.Fatalf("artifact left: %v", err)
			}
			if _, err := os.Stat(e.o.StateDir); err != nil {
				t.Fatalf("state removed: %v", err)
			}
			repeat, err := Uninstall(context.Background(), e.o)
			if err != nil || !repeat.OK || repeat.Service != "absent" || repeat.BinaryResult != "absent" {
				t.Fatalf("repeat uninstall %+v %v", repeat, err)
			}
		})
	}
}

func TestInstallRefusals(t *testing.T) {
	e := newEnv(t, "systemd")
	// An artifact at the daemon's path without the marker is never replaced.
	os.MkdirAll(filepath.Dir(e.o.Services.DaemonArtifact()), 0755)
	os.WriteFile(e.o.Services.DaemonArtifact(), []byte("[Service]\nExecStart=/usr/bin/other\n"), 0644)
	if r, err := Install(context.Background(), e.o); err == nil || r.OK || !strings.Contains(err.Error(), "service_artifact_unowned") {
		t.Fatalf("unowned artifact: %v", err)
	}
	if r, err := Uninstall(context.Background(), e.o); err == nil || r.OK || !strings.Contains(err.Error(), "service_artifact_unowned") {
		t.Fatalf("unowned removal: %v", err)
	}
	os.Remove(e.o.Services.DaemonArtifact())
	// A Python-era installation refuses a plain install.
	os.MkdirAll(e.o.PythonPrefix, 0700)
	os.WriteFile(filepath.Join(e.o.PythonPrefix, "install.json"), []byte(`{"state_root": "/x"}`), 0600)
	if r, err := Install(context.Background(), e.o); err == nil || r.OK || !strings.Contains(err.Error(), "python_install_present") {
		t.Fatalf("python present: %v", err)
	}
	e.o.Upgrade = true
	// Without a reachable manager the install starts the daemon in the background; the
	// background tests below cover it (#619).
	e.r.fail = func(argv []string) bool { return argv[0] == "systemctl" }
	newDaemon(e, "v2")
	if r, err := Install(context.Background(), e.o); err != nil || r.Service != "background" {
		t.Fatalf("manual %+v %v", r, err)
	}
	e.o.Status = func(context.Context, string, string) (json.RawMessage, error) { return json.RawMessage(`{}`), nil }
	e.o.Wait = 0
	// --no-start stages without any manager call.
	e.r.calls = nil
	e.o.NoStart = true
	if r, err := Install(context.Background(), e.o); err != nil || r.Service != "staged" || len(e.r.calls) != 0 {
		t.Fatalf("staged %+v %v %v", r, err, e.r.calls)
	}
}

func TestInstallPathLink(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "systemd")
	home := e.o.Services.Home
	linkDir := filepath.Join(home, ".local", "bin")
	link := filepath.Join(linkDir, "koinon")

	// The link directory is not on PATH: the link is made and the report names the step.
	r, err := Install(ctx, e.o)
	if err != nil || r.Link != link || r.LinkResult != "created" || r.OnPath != "" ||
		r.PathStep != `add `+linkDir+` to PATH in your shell's startup file: export PATH="`+linkDir+`:$PATH"` {
		t.Fatalf("not on PATH %+v %v", r, err)
	}
	if target, err := os.Readlink(link); err != nil || target != r.Binary {
		t.Fatalf("link %q %v", target, err)
	}

	// On PATH, koinon runs the installed binary and no step is needed.
	e.o.Path = "relative:" + linkDir
	if r, err = Install(ctx, e.o); err != nil || r.LinkResult != "unchanged" || r.OnPath != link || r.PathStep != "" {
		t.Fatalf("on PATH %+v %v", r, err)
	}

	// Another koinon earlier on PATH, such as the Homebrew copy, is named.
	brew := filepath.Join(home, "brew", "bin")
	os.MkdirAll(brew, 0755)
	os.WriteFile(filepath.Join(brew, "koinon"), []byte("other"), 0755)
	e.o.Path = brew + string(filepath.ListSeparator) + linkDir
	if r, err = Install(ctx, e.o); err != nil || r.OnPath != filepath.Join(brew, "koinon") ||
		r.PathStep != "PATH runs "+r.OnPath+" first; put "+linkDir+" before its directory in PATH, or run "+r.Binary {
		t.Fatalf("other on PATH %+v %v", r, err)
	}

	// Uninstall removes the link it made; a repeat finds nothing.
	if u, err := Uninstall(ctx, e.o); err != nil || u.LinkResult != "removed" {
		t.Fatalf("uninstall %+v %v", u, err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("link left: %v", err)
	}
	if u, err := Uninstall(ctx, e.o); err != nil || u.LinkResult != "absent" {
		t.Fatalf("repeat uninstall %+v %v", u, err)
	}

	// A link the install did not make is used but never removed.
	os.Symlink(Binary(e.o.Prefix), link)
	if r, err = Install(ctx, e.o); err != nil || r.LinkResult != "unchanged" {
		t.Fatalf("existing link %+v %v", r, err)
	}
	if u, err := Uninstall(ctx, e.o); err != nil || u.LinkResult != "kept" {
		t.Fatalf("existing link uninstall %+v %v", u, err)
	}
	os.Remove(link)

	// A made link that now points elsewhere is kept.
	if r, err = Install(ctx, e.o); err != nil || r.LinkResult != "created" {
		t.Fatalf("relink %+v %v", r, err)
	}
	os.Remove(link)
	os.Symlink(filepath.Join(brew, "koinon"), link)
	if u, err := Uninstall(ctx, e.o); err != nil || u.LinkResult != "kept" {
		t.Fatalf("retargeted uninstall %+v %v", u, err)
	}
	if target, _ := os.Readlink(link); target != filepath.Join(brew, "koinon") {
		t.Fatalf("retargeted link changed: %q", target)
	}
	os.Remove(link)

	// Another file at the link's path is never replaced.
	os.WriteFile(link, []byte("mine"), 0755)
	e.o.Path = linkDir
	if r, err = Install(ctx, e.o); err != nil || r.LinkResult != "occupied" || r.OnPath != link ||
		r.PathStep != link+" is not a link to the installed binary; replace it with ln -sf "+r.Binary+" "+link+", or run "+r.Binary {
		t.Fatalf("occupied %+v %v", r, err)
	}
	if u, err := Uninstall(ctx, e.o); err != nil || u.LinkResult != "kept" {
		t.Fatalf("occupied uninstall %+v %v", u, err)
	}
	if data, _ := os.ReadFile(link); string(data) != "mine" {
		t.Fatalf("occupied file changed: %q", data)
	}
	if _, err := os.Stat(e.o.Prefix); !os.IsNotExist(err) {
		t.Fatalf("prefix left: %v", err)
	}
}

// An install that the installed binary runs copies nothing. When another koinon on PATH,
// such as the Homebrew copy after brew upgrade, has other content, the report names it and
// the step that installs it (#380).
func TestInstallNamesOtherBinaryWhenTheInstalledCopyRuns(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "systemd")
	linkDir := filepath.Join(e.o.Services.Home, ".local", "bin")
	brew := filepath.Join(e.o.Services.Home, "brew", "bin")
	other := filepath.Join(brew, "koinon")
	os.MkdirAll(brew, 0755)
	e.o.Path = linkDir + string(filepath.ListSeparator) + brew
	if r, err := Install(ctx, e.o); err != nil || r.BinaryResult != "replaced" || r.OtherBinary != "" || r.SourceStep != "" {
		t.Fatalf("first install %+v %v", r, err)
	}
	e.o.Source = filepath.Join(linkDir, "koinon")

	// No other koinon, then an identical copy: nothing to name.
	for _, content := range []string{"", "synthetic binary"} {
		if content != "" {
			os.WriteFile(other, []byte(content), 0755)
		}
		if r, err := Install(ctx, e.o); err != nil || r.BinaryResult != "unchanged" || r.OtherBinary != "" || r.SourceStep != "" {
			t.Fatalf("other %q: %+v %v", content, r, err)
		}
	}

	// A newer copy later on PATH is named, with its install step.
	os.WriteFile(other, []byte("newer binary"), 0755)
	r, err := Install(ctx, e.o)
	if err != nil || !r.OK || r.BinaryResult != "unchanged" || r.OnPath != e.o.Source || r.OtherBinary != other ||
		r.SourceStep != "this ran the installed binary, so nothing was copied; to install "+other+", run '"+other+"' install" {
		t.Fatalf("newer other %+v %v", r, err)
	}

	// The step's command runs in a POSIX shell, also from a directory with a space and a quote.
	quoted := filepath.Join(e.o.Services.Home, "brew source's copy", "bin")
	os.MkdirAll(quoted, 0755)
	os.WriteFile(filepath.Join(quoted, "koinon"), []byte("#!/bin/sh\necho ran \"$0\" \"$@\"\n"), 0755)
	e.o.Path = linkDir + string(filepath.ListSeparator) + quoted
	r, err = Install(ctx, e.o)
	_, command, _ := strings.Cut(r.SourceStep, ", run ")
	out, runErr := exec.Command("/bin/sh", "-c", command).CombinedOutput()
	if err != nil || r.OtherBinary != filepath.Join(quoted, "koinon") || runErr != nil ||
		string(out) != "ran "+filepath.Join(quoted, "koinon")+" install\n" {
		t.Fatalf("quoted step %+v %v: %q %v", r, err, out, runErr)
	}
	e.o.Path = linkDir + string(filepath.ListSeparator) + brew

	// Installing from the other binary copies it and names nothing.
	e.o.Source = other
	if r, err := Install(ctx, e.o); err != nil || r.BinaryResult != "replaced" || r.OtherBinary != "" || r.SourceStep != "" {
		t.Fatalf("from other %+v %v", r, err)
	}
	if data, _ := os.ReadFile(r.Binary); string(data) != "newer binary" {
		t.Fatalf("installed %q", data)
	}
}

func TestInstallLinkMarkerRefusesUnrelatedFile(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"symlink", "file"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t, "systemd")
			retained := filepath.Join(t.TempDir(), "retained")
			os.WriteFile(retained, []byte("unrelated"), 0600)
			marker := filepath.Join(e.o.Prefix, "link")
			os.MkdirAll(e.o.Prefix, 0755)
			if kind == "symlink" {
				os.Symlink(retained, marker)
			} else {
				os.WriteFile(marker, []byte("unrelated"), 0600)
			}
			// Install and uninstall refuse the marker and change neither file.
			if _, err := Install(ctx, e.o); err == nil || !strings.Contains(err.Error(), "link_marker_invalid") {
				t.Fatalf("install: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(e.o.Services.Home, ".local", "bin", "koinon")); !os.IsNotExist(err) {
				t.Fatalf("link made: %v", err)
			}
			if _, err := Uninstall(ctx, e.o); err == nil || !strings.Contains(err.Error(), "link_marker_invalid") {
				t.Fatalf("uninstall: %v", err)
			}
			if data, _ := os.ReadFile(retained); string(data) != "unrelated" {
				t.Fatalf("retained file changed: %q", data)
			}
			if kind == "file" {
				if data, _ := os.ReadFile(marker); string(data) != "unrelated" {
					t.Fatalf("marker file changed: %q", data)
				}
			}
		})
	}
}

func TestInstallReportsRelativePathEntries(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "systemd")
	linkDir := filepath.Join(e.o.Services.Home, ".local", "bin")
	wd := t.TempDir()
	t.Chdir(wd)
	os.MkdirAll(filepath.Join(wd, "rel"), 0755)
	os.WriteFile(filepath.Join(wd, "rel", "koinon"), []byte("relative"), 0755)
	os.WriteFile(filepath.Join(wd, "koinon"), []byte("current"), 0755)
	sep := string(filepath.ListSeparator)
	// A relative entry before the link directory runs first, as in a shell.
	e.o.Path = "rel" + sep + linkDir
	r, err := Install(ctx, e.o)
	if err != nil || r.OnPath != filepath.Join(wd, "rel", "koinon") ||
		r.PathStep != "PATH runs "+r.OnPath+" first; put "+linkDir+" before its directory in PATH, or run "+r.Binary {
		t.Fatalf("relative entry %+v %v", r, err)
	}
	// An empty entry is the current directory.
	e.o.Path = sep + linkDir
	if r, err = Install(ctx, e.o); err != nil || r.OnPath != filepath.Join(wd, "koinon") {
		t.Fatalf("empty entry %+v %v", r, err)
	}
	// After the link directory, neither matters.
	e.o.Path = linkDir + sep + "rel" + sep
	if r, err = Install(ctx, e.o); err != nil || r.OnPath != filepath.Join(linkDir, "koinon") || r.PathStep != "" {
		t.Fatalf("link first %+v %v", r, err)
	}
}

// An install records the launcher CLI of each other family that an earlier setup configured,
// and reports only those; the named families are set up as before (#273).
func TestInstallAdoptsEarlierSetup(t *testing.T) {
	e := newEnv(t, "systemd")
	e.o.Agents = []string{"codex", "claude"}
	e.adopted = map[string]bool{"agy": true}
	r, err := Install(context.Background(), e.o)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e.adopts, []string{"agy " + r.Binary + " " + e.o.StateDir, "opencode " + r.Binary + " " + e.o.StateDir, "grok " + r.Binary + " " + e.o.StateDir}) {
		t.Fatalf("adopt calls %v", e.adopts)
	}
	if len(r.Agents) != 3 || r.Agents[2].Family != "agy" {
		t.Fatalf("agents %+v", r.Agents)
	}
	e = newEnv(t, "launchd")
	e.o.Adopt = func(context.Context, setup.Options) (setup.Report, bool, error) {
		return setup.Report{}, false, errors.New("unsafe launcher configuration")
	}
	if _, err := Install(context.Background(), e.o); err == nil || err.Error() != "record claude launcher: unsafe launcher configuration" {
		t.Fatalf("adopt failure: %v", err)
	}
}

// homebrewKeg writes a koinon keg as Homebrew pours it under brew: the binary, its receipt,
// the opt link to the keg and the bin link to the binary. It returns the bin link.
func homebrewKeg(t *testing.T, brew, version, content string) string {
	t.Helper()
	keg := filepath.Join(brew, "Cellar", "koinon", version)
	if err := os.MkdirAll(filepath.Join(keg, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keg, "bin", "koinon"), []byte(content), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keg, "INSTALL_RECEIPT.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		filepath.Join(brew, "opt", "koinon"): filepath.Join("..", "Cellar", "koinon", version),
		filepath.Join(brew, "bin", "koinon"): filepath.Join("..", "Cellar", "koinon", version, "bin", "koinon"),
	} {
		os.MkdirAll(filepath.Dir(link), 0755)
		os.Remove(link)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(brew, "bin", "koinon")
}

// A user-mode install from a Homebrew keg links the installed binary to the formula's opt
// path, so brew upgrade alone replaces what the service runs (#397). Any other source is
// copied over the link, and the uninstall removes the link and keeps the keg.
func TestInstallLinksAHomebrewKeg(t *testing.T) {
	for _, backend := range []string{"systemd", "launchd"} {
		t.Run(backend, func(t *testing.T) {
			ctx := context.Background()
			e := newEnv(t, backend)
			e.o.Agents = []string{"claude"}
			// The installer resolves the keg's path; on macOS the temporary directory is under a
			// link (/var to /private/var).
			tmp, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			brew := filepath.Join(tmp, "brew")
			opt := filepath.Join(brew, "opt", "koinon", "bin", "koinon")
			e.o.Source = homebrewKeg(t, brew, "0.3.1", "release 0.3.1")
			r, err := Install(ctx, e.o)
			if err != nil || !r.OK || r.BinaryResult != "linked" {
				t.Fatalf("install %+v %v", r, err)
			}
			if target, err := os.Readlink(r.Binary); err != nil || target != opt {
				t.Fatalf("installed binary links to %q: %v", target, err)
			}
			artifact, _ := os.ReadFile(r.Artifact)
			if !strings.Contains(string(artifact), r.Binary) || len(e.setups) != 1 || e.setups[0] != "claude "+r.Binary {
				t.Fatalf("artifact %s, setup %v", artifact, e.setups)
			}
			if again, err := Install(ctx, e.o); err != nil || again.BinaryResult != "unchanged" {
				t.Fatalf("repeat %+v %v", again, err)
			}
			// brew upgrade: a new keg and the opt link moved to it. The installed path runs it.
			e.o.Source = homebrewKeg(t, brew, "0.3.2", "release 0.3.2")
			if data, err := os.ReadFile(r.Binary); err != nil || string(data) != "release 0.3.2" {
				t.Fatalf("after the upgrade %q %v", data, err)
			}
			if again, err := Install(ctx, e.o); err != nil || again.BinaryResult != "unchanged" {
				t.Fatalf("install from the new keg %+v %v", again, err)
			}

			// Not a keg: no receipt, an opt link elsewhere, or a plain download. Each is copied.
			receipt := filepath.Join(brew, "Cellar", "koinon", "0.3.2", "INSTALL_RECEIPT.json")
			os.Rename(receipt, receipt+".moved")
			if got, err := Install(ctx, e.o); err != nil || got.BinaryResult != "replaced" {
				t.Fatalf("without receipt %+v %v", got, err)
			}
			if info, err := os.Lstat(r.Binary); err != nil || !info.Mode().IsRegular() {
				t.Fatalf("copy %v %v", info, err)
			}
			os.Rename(receipt+".moved", receipt)
			if got, err := Install(ctx, e.o); err != nil || got.BinaryResult != "linked" {
				t.Fatalf("relink %+v %v", got, err)
			}
			os.Remove(filepath.Join(brew, "opt", "koinon"))
			os.Symlink(t.TempDir(), filepath.Join(brew, "opt", "koinon"))
			if got, err := Install(ctx, e.o); err != nil || got.BinaryResult != "replaced" {
				t.Fatalf("foreign opt %+v %v", got, err)
			}
			homebrewKeg(t, brew, "0.3.2", "release 0.3.2")
			if got, err := Install(ctx, e.o); err != nil || got.BinaryResult != "linked" {
				t.Fatalf("relink %+v %v", got, err)
			}
			// The same content as the keg, but from a download: a copy, not "unchanged".
			download := filepath.Join(t.TempDir(), "koinon")
			os.WriteFile(download, []byte("release 0.3.2"), 0755)
			e.o.Source = download
			if got, err := Install(ctx, e.o); err != nil || got.BinaryResult != "replaced" {
				t.Fatalf("download over the link %+v %v", got, err)
			}
			if info, err := os.Lstat(r.Binary); err != nil || !info.Mode().IsRegular() {
				t.Fatalf("copy %v %v", info, err)
			}

			e.o.Source = filepath.Join(brew, "bin", "koinon")
			if got, err := Install(ctx, e.o); err != nil || got.BinaryResult != "linked" {
				t.Fatalf("relink %+v %v", got, err)
			}
			u, err := Uninstall(ctx, e.o)
			if err != nil || !u.OK || u.BinaryResult != "removed" {
				t.Fatalf("uninstall %+v %v", u, err)
			}
			if _, err := os.Lstat(r.Binary); !os.IsNotExist(err) {
				t.Fatalf("link left: %v", err)
			}
			if data, err := os.ReadFile(opt); err != nil || string(data) != "release 0.3.2" {
				t.Fatalf("keg after uninstall %q %v", data, err)
			}
		})
	}
}

// OpenCode gets a slash command for each skill entry only when its configuration directory
// exists; a repeated install changes nothing, a file the person wrote is kept, and the
// uninstall removes Koinon's files of any version and the then empty commands directory (#603).
func TestInstallOpenCodeCommands(t *testing.T) {
	e := newEnv(t, "systemd")
	r, err := Install(context.Background(), e.o)
	if err != nil || !r.OK || len(r.OpenCodeCommands) != 0 {
		t.Fatalf("install without OpenCode %+v %v", r.OpenCodeCommands, err)
	}
	if _, err := os.Lstat(e.o.Opencode); !os.IsNotExist(err) {
		t.Fatalf("made OpenCode's directory: %v", err)
	}
	if err := os.MkdirAll(e.o.Opencode, 0o700); err != nil {
		t.Fatal(err)
	}
	commands, err := core.OpenCodeCommands()
	if err != nil {
		t.Fatal(err)
	}
	want := func(result string) map[string]string {
		m := map[string]string{}
		for _, command := range commands {
			m["opencode "+command.Name] = result
		}
		return m
	}
	r, err = Install(context.Background(), e.o)
	if err != nil || !r.OK || !reflect.DeepEqual(teamResults(r.OpenCodeCommands), want("created")) {
		t.Fatalf("install %+v %v", r.OpenCodeCommands, err)
	}
	for _, command := range commands {
		path := core.OpenCodeCommandPath(e.o.Opencode, command.Name)
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, command.Content) {
			t.Fatalf("%s: %q %v", path, data, err)
		}
	}
	again, err := Install(context.Background(), e.o)
	if err != nil || !reflect.DeepEqual(teamResults(again.OpenCodeCommands), want("unchanged")) {
		t.Fatalf("repeat %+v %v", again.OpenCodeCommands, err)
	}
	mine := core.OpenCodeCommandPath(e.o.Opencode, commands[1].Name)
	if err := os.WriteFile(mine, []byte("my own command\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	kept, err := Install(context.Background(), e.o)
	expect := want("unchanged")
	expect["opencode "+commands[1].Name] = "kept"
	if err != nil || !reflect.DeepEqual(teamResults(kept.OpenCodeCommands), expect) {
		t.Fatalf("install over a custom file %+v %v", kept.OpenCodeCommands, err)
	}
	u, err := Uninstall(context.Background(), e.o)
	removed := want("removed")
	removed["opencode "+commands[1].Name] = "kept"
	if err != nil || !u.OK || !reflect.DeepEqual(teamResults(u.OpenCodeCommands), removed) {
		t.Fatalf("uninstall %+v %v", u.OpenCodeCommands, err)
	}
	if data, _ := os.ReadFile(mine); string(data) != "my own command\n" {
		t.Fatalf("custom command changed: %q", data)
	}
	if _, err := os.Stat(filepath.Join(e.o.Opencode, "commands")); err != nil {
		t.Fatalf("commands directory with a custom file: %v", err)
	}
	os.Remove(mine)
	if r, err := Install(context.Background(), e.o); err != nil || !reflect.DeepEqual(teamResults(r.OpenCodeCommands), want("created")) {
		t.Fatalf("reinstall %+v %v", r.OpenCodeCommands, err)
	}
	if u, err := Uninstall(context.Background(), e.o); err != nil || !reflect.DeepEqual(teamResults(u.OpenCodeCommands), want("removed")) {
		t.Fatalf("uninstall %+v %v", u.OpenCodeCommands, err)
	}
	if _, err := os.Lstat(filepath.Join(e.o.Opencode, "commands")); !os.IsNotExist(err) {
		t.Fatalf("commands directory left: %v", err)
	}
	repeat, err := Uninstall(context.Background(), e.o)
	if err != nil || !reflect.DeepEqual(teamResults(repeat.OpenCodeCommands), want("absent")) {
		t.Fatalf("repeat uninstall %+v %v", repeat.OpenCodeCommands, err)
	}
}

// A command file that cannot be written fails the install with opencode_command_failed and
// its path, after the skill entries (#603).
func TestInstallOpenCodeCommandFailure(t *testing.T) {
	e := newEnv(t, "systemd")
	if err := os.MkdirAll(e.o.Opencode, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.o.Opencode, "commands"), []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	commands, err := core.OpenCodeCommands()
	if err != nil {
		t.Fatal(err)
	}
	r, err := Install(context.Background(), e.o)
	if err == nil || !strings.Contains(err.Error(), "opencode_command_failed: "+core.OpenCodeCommandPath(e.o.Opencode, commands[0].Name)) ||
		r.OK || len(r.TeamSkills) == 0 {
		t.Fatalf("install %+v %v", r, err)
	}
}

// The background start runs serve in its own session, so it stays when the install's terminal
// closes, and appends its output to the log (#619).
func TestBackgroundStart(t *testing.T) {
	dir := t.TempDir()
	binary, pidFile := filepath.Join(dir, "koinon"), filepath.Join(dir, "pid")
	script := "#!/bin/sh\necho \"$@\"\necho $$ > " + pidFile + ".tmp && mv " + pidFile + ".tmp " + pidFile + "\nsleep 10\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "daemon.log")
	os.WriteFile(log, []byte("earlier\n"), 0o600)
	started, err := background(binary, filepath.Join(dir, "state"), log)
	if err != nil {
		t.Fatal(err)
	}
	defer started.Release()
	var pid int
	for deadline := time.Now().Add(5 * time.Second); pid == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(pidFile); err == nil {
			fmt.Sscan(string(data), &pid)
		}
	}
	if pid == 0 || pid != started.PID {
		t.Fatalf("the background start ran %d, reported %d", pid, started.PID)
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	// A new session's leader leads its own process group.
	if group, err := syscall.Getpgid(pid); err != nil || group != pid {
		t.Fatalf("process group %d of %d: %v", group, pid, err)
	}
	if data, _ := os.ReadFile(log); string(data) != "earlier\nserve --state-dir "+filepath.Join(dir, "state")+" --lock-wait "+platform.LockWait+"\n" {
		t.Fatalf("log %q", data)
	}
}

// fakeDaemon models the daemons on one state directory without a service manager: the one
// that answers, the starts that Background makes and the stops that Stop sends (#619).
type fakeDaemon struct {
	running   bool
	pid       int
	version   string
	answers   bool   // whether a start answers
	start     string // the version that a start runs
	starts    []int
	stops     []int
	aborts    []int
	unstopped bool // whether the answering daemon ignores its stop
	// exitAfter, when above zero, is how many more answers the running daemon gives before it
	// exits for its new binary; replace makes its manager start a daemon of start in its place.
	exitAfter int
	replace   bool
	// binary, when set, is the installed binary whose content the running daemon started
	// from: once the content changes, its manager has started a daemon of start in its place.
	binary, content string
}

// newDaemon gives e a fake daemon whose starts run version and answer, with no daemon running.
func newDaemon(e *env, version string) *fakeDaemon {
	d := &fakeDaemon{answers: true, start: version}
	e.o.Version, e.o.Wait = version, 500*time.Millisecond
	e.o.Status = func(context.Context, string, string) (json.RawMessage, error) {
		if d.binary != "" {
			if data, _ := os.ReadFile(d.binary); string(data) != d.content {
				d.binary, d.running, d.pid, d.version = "", true, d.pid+100, d.start
			}
		}
		if !d.running {
			return nil, errors.New("connection refused")
		}
		if d.exitAfter > 0 {
			if d.exitAfter--; d.exitAfter == 0 {
				d.running = false
				if d.replace {
					d.running, d.pid, d.version = true, d.pid+100, d.start
				}
			}
		}
		return json.RawMessage(fmt.Sprintf(`{"pid":%d,"version":%q}`, d.pid, d.version)), nil
	}
	e.o.Background = func(string, string, string) (Started, error) {
		pid := 5000 + len(d.starts)
		d.starts = append(d.starts, pid)
		if d.answers {
			d.running, d.pid, d.version = true, pid, d.start
		}
		abort := func() error {
			d.aborts = append(d.aborts, pid)
			return nil
		}
		return Started{PID: pid, Abort: abort, Release: func() error { return nil }}, nil
	}
	e.o.Stop = func(pid int) error {
		d.stops = append(d.stops, pid)
		if pid == d.pid && !d.unstopped {
			d.running = false
		}
		return nil
	}
	return d
}

// Without a reachable manager the install starts the daemon in the background, waits for a
// daemon of its version and names the step after a restart, with this installation's prefix
// and state directory (#619).
func TestBackgroundInstall(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "systemd")
	e.r.fail = func(argv []string) bool { return argv[0] == "systemctl" }
	d := newDaemon(e, "v2")
	log := filepath.Join(e.o.StateDir, "daemon.log")
	r, err := Install(ctx, e.o)
	restart := r.Binary + " install --prefix " + e.o.Prefix + " --state-dir " + e.o.StateDir
	if err != nil || !r.OK || r.Service != "background" || r.DaemonLog != log || r.StartCommand != r.Binary+" serve --state-dir "+e.o.StateDir ||
		!strings.HasSuffix(r.RestartStep, "After this machine or container restarts, or after brew upgrade koinon, start it again with: "+restart) ||
		len(d.starts) != 1 || len(d.stops) != 0 {
		t.Fatalf("background %+v %v %+v", r, err, d)
	}
	// A repeated install keeps the answering daemon of its version: no start waits behind it.
	if r, err := Install(ctx, e.o); err != nil || !r.OK || r.Service != "background" || len(d.starts) != 1 || len(d.stops) != 0 {
		t.Fatalf("repeat %+v %v %+v", r, err, d)
	}
	// A daemon of another version exits for its new binary; the install waits for that, sends
	// no signal, and then starts the new one.
	d.version, d.exitAfter = "v1", 3
	if r, err := Install(ctx, e.o); err != nil || !r.OK || len(d.starts) != 2 || len(d.stops) != 0 || d.version != "v2" {
		t.Fatalf("upgrade %+v %v %+v", r, err, d)
	}
	// A manager that starts the new daemon in the old one's place leaves nothing to start.
	d.version, d.exitAfter, d.replace = "v1", 3, true
	if r, err := Install(ctx, e.o); err != nil || !r.OK || len(d.starts) != 2 || len(d.stops) != 0 || d.version != "v2" {
		t.Fatalf("replaced by its manager %+v %v %+v", r, err, d)
	}
	d.replace = false
	// A manager that replaces the old daemon as soon as the binary changes, before the
	// install reads the status again: the new daemon of this version qualifies at once.
	content, _ := os.ReadFile(Binary(e.o.Prefix))
	d.version, d.binary, d.content = "v1", Binary(e.o.Prefix), string(content)
	os.WriteFile(e.o.Source, []byte("synthetic binary, replaced by its manager"), 0700)
	old := d.pid
	if r, err := Install(ctx, e.o); err != nil || !r.OK || r.BinaryResult != "replaced" || len(d.starts) != 2 || len(d.stops) != 0 || d.version != "v2" || d.pid == old {
		t.Fatalf("replaced at the binary change %+v %v %+v", r, err, d)
	}
	// A manager that starts the daemon as the binary changes, when none answered before:
	// it qualifies at once too.
	content, _ = os.ReadFile(Binary(e.o.Prefix))
	d.running, d.binary, d.content = false, Binary(e.o.Prefix), string(content)
	os.WriteFile(e.o.Source, []byte("synthetic binary, started by its manager"), 0700)
	if r, err := Install(ctx, e.o); err != nil || !r.OK || r.BinaryResult != "replaced" || len(d.starts) != 2 || len(d.stops) != 0 || !d.running || d.version != "v2" {
		t.Fatalf("started at the binary change %+v %v %+v", r, err, d)
	}
	// A changed binary also waits for a daemon of the same version to exit.
	os.WriteFile(e.o.Source, []byte("synthetic binary, rebuilt"), 0700)
	d.exitAfter = 3
	if r, err := Install(ctx, e.o); err != nil || !r.OK || r.BinaryResult != "replaced" || len(d.starts) != 3 || len(d.stops) != 0 {
		t.Fatalf("changed binary %+v %v %+v", r, err, d)
	}
	// An old daemon that keeps answering fails the install before any start.
	d.version = "v1"
	if r, err := Install(ctx, e.o); err == nil || r.OK || !strings.Contains(err.Error(), "the daemon of version v1 (process "+strconv.Itoa(d.pid)+") still answers") ||
		len(d.starts) != 3 || len(d.stops) != 0 {
		t.Fatalf("old daemon stays %+v %v %+v", r, err, d)
	}
	// An old daemon's answer never counts for a start that does not answer; that start ends
	// before the failure, so it cannot take the state directory later.
	d.exitAfter, d.answers = 3, false
	r, err = Install(ctx, e.o)
	if err == nil || r.OK || !strings.HasPrefix(err.Error(), "daemon_not_started: ") || !strings.Contains(err.Error(), "its log is "+log) ||
		len(d.starts) != 4 || len(d.stops) != 0 || !reflect.DeepEqual(d.aborts, []int{d.starts[3]}) {
		t.Fatalf("old daemon answers %+v %v %+v", r, err, d)
	}
	d.running = false
	// A start that fails fails the install.
	e.o.Background = func(string, string, string) (Started, error) { return Started{}, errors.New("exec format error") }
	if r, err := Install(ctx, e.o); err == nil || r.OK || !strings.Contains(err.Error(), "did not start in the background: exec format error") {
		t.Fatalf("start failure %+v %v", r, err)
	}
}

// The uninstall stops a daemon that still answers after the managed services are gone: one
// that the install started without a manager, also when the manager answers again (#619).
func TestUninstallStopsBackgroundDaemon(t *testing.T) {
	for _, manager := range []bool{false, true} {
		e := newEnv(t, "systemd")
		e.r.fail = func(argv []string) bool { return argv[0] == "systemctl" }
		d := newDaemon(e, "v2")
		if r, err := Install(context.Background(), e.o); err != nil || r.Service != "background" {
			t.Fatalf("install %+v %v", r, err)
		}
		if manager {
			e.r.fail = nil
		}
		pid := d.pid
		r, err := Uninstall(context.Background(), e.o)
		if err != nil || !r.OK || r.Service != "removed" || !reflect.DeepEqual(d.stops, []int{pid}) || d.running {
			t.Fatalf("manager %v: uninstall %+v %v %+v", manager, r, err, d)
		}
	}
	// A daemon that still answers after its stop fails the uninstall.
	e := newEnv(t, "systemd")
	e.r.fail = func(argv []string) bool { return argv[0] == "systemctl" }
	d := newDaemon(e, "v2")
	Install(context.Background(), e.o)
	d.unstopped = true
	if r, err := Uninstall(context.Background(), e.o); err == nil || r.OK || !strings.Contains(err.Error(), "service_stop_failed: the background daemon "+strconv.Itoa(d.pid)+" still answers") {
		t.Fatalf("daemon that stays %+v %v", r, err)
	}
}

// Aborting a start ends it, with SIGKILL when it ignores SIGTERM, and reaps it before it
// returns (#619).
func TestBackgroundAbort(t *testing.T) {
	defer func(wait time.Duration) { abortWait = wait }(abortWait)
	abortWait = 300 * time.Millisecond
	for _, script := range []string{"exec sleep 30\n", "trap '' TERM\nsleep 30 &\nwait\nsleep 30\n"} {
		dir := t.TempDir()
		binary := filepath.Join(dir, "koinon")
		if err := os.WriteFile(binary, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
			t.Fatal(err)
		}
		started, err := background(binary, filepath.Join(dir, "state"), filepath.Join(dir, "daemon.log"))
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		if err := started.Abort(); err != nil {
			t.Fatalf("%q: abort: %v", script, err)
		}
		// A reaped process is gone, also as a zombie.
		if err := syscall.Kill(started.PID, 0); !errors.Is(err, syscall.ESRCH) {
			syscall.Kill(-started.PID, syscall.SIGKILL)
			t.Fatalf("%q: process %d after the abort: %v", script, started.PID, err)
		}
		// The trapped script's own sleep is in the start's process group.
		syscall.Kill(-started.PID, syscall.SIGKILL)
	}
}

func TestInstallRemovesRetiredTeamSkillsAndOpenCodeCommands(t *testing.T) {
	e := newEnv(t, "systemd")
	if err := os.MkdirAll(e.o.Opencode, 0o700); err != nil {
		t.Fatal(err)
	}

	writeFile := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	intactEntry := func(name, item, desc string) string {
		return "---\nname: " + name + "\ndescription: " + strconv.Quote(desc) + "\n---\n\n" +
			"Call the koinon library_read tool for item skill." + item + " and follow the returned procedure. It reads\n" +
			"this repository's facts from .koinon/skills/" + item + ".md as its Repository facts section says. If the\n" +
			"tool is unavailable, stop and report that.\n"
	}
	const refusalReviewDesc = "Review another agent family's frozen commit for new refusals, gates and restrictions that have no source, and for maintainer decisions recorded without their context, and record a commit-bound verdict."
	const refusalAuditDesc = "Audit a whole repository for refusal traps, once and on request. A refusal trap is text, a setting, a hook, a code condition or a test that blocks approved work with no source. Produces one inventory grouped by root cause, and one fix proposal for each root cause. Use when agents refuse legitimate work or ask for the same approval again and again."
	const personalEntry = "---\nname: koinon-refusal-review\n---\n\npersonal custom review instructions\n"
	editedBodyEntry := intactEntry("koinon-refusal-audit", "refusal-audit", refusalAuditDesc) + "\nPersonal appended note.\n"
	editedDescEntry := intactEntry("koinon-refusal-review", "refusal-review", "My custom menu description.")

	claudeRetired := core.ClaudeSkillPath(e.o.ClaudeConfig, "koinon-refusal-review")
	claudeRetiredAudit := core.ClaudeSkillPath(e.o.ClaudeConfig, "koinon-refusal-audit")
	codexPersonal := core.CodexSkillPath(e.o.Services.Home, "koinon-refusal-review")
	codexEditedBody := core.CodexSkillPath(e.o.Services.Home, "koinon-refusal-audit")
	opencodeEditedDesc := filepath.Join(e.o.Opencode, "skills", "koinon-refusal-review", "SKILL.md")
	writeFile(claudeRetired, intactEntry("koinon-refusal-review", "refusal-review", refusalReviewDesc))
	writeFile(claudeRetiredAudit, intactEntry("koinon-refusal-audit", "refusal-audit", refusalAuditDesc))
	writeFile(codexPersonal, personalEntry)
	writeFile(codexEditedBody, editedBodyEntry)
	writeFile(opencodeEditedDesc, editedDescEntry)

	opencodeRetired := core.OpenCodeCommandPath(e.o.Opencode, "koinon-refusal-review")
	opencodePersonal := core.OpenCodeCommandPath(e.o.Opencode, "koinon-refusal-audit")
	head := "---\ndescription: \"old\"\n---\n\n"
	tail := "Load the `koinon-refusal-review` skill with the skill tool and follow it exactly. $ARGUMENTS\n"
	sum := sha256.Sum256([]byte(head + tail))
	writeFile(opencodeRetired, head+"<!-- koinon:command sha256="+hex.EncodeToString(sum[:])+" written by Koinon; an edited file is kept -->\n"+tail)
	writeFile(opencodePersonal, "personal opencode command\n")

	var r Report
	if err := installPickupSkills(e.o, &r); err != nil {
		t.Fatalf("installPickupSkills: %v", err)
	}

	for _, gone := range []string{claudeRetired, claudeRetiredAudit, opencodeRetired} {
		if _, err := os.Lstat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("retired Koinon file still present: %s (%v)", gone, err)
		}
	}
	if data, err := os.ReadFile(codexPersonal); err != nil || string(data) != personalEntry {
		t.Errorf("personal skill file was modified: %q %v", data, err)
	}
	if data, err := os.ReadFile(codexEditedBody); err != nil || string(data) != editedBodyEntry {
		t.Errorf("edited skill file with marker was modified: %q %v", data, err)
	}
	if data, err := os.ReadFile(opencodeEditedDesc); err != nil || string(data) != editedDescEntry {
		t.Errorf("skill file with edited description was modified: %q %v", data, err)
	}
	if data, err := os.ReadFile(opencodePersonal); err != nil || string(data) != "personal opencode command\n" {
		t.Errorf("personal OpenCode command was modified: %q %v", data, err)
	}
	for _, present := range []string{
		core.ClaudeSkillPath(e.o.ClaudeConfig, "koinon-source-review"),
		core.ClaudeSkillPath(e.o.ClaudeConfig, "koinon-source-audit"),
		core.ClaudeSkillPath(e.o.ClaudeConfig, "koinon-comment-audit"),
		core.OpenCodeCommandPath(e.o.Opencode, "koinon-source-review"),
		core.OpenCodeCommandPath(e.o.Opencode, "koinon-source-audit"),
		core.OpenCodeCommandPath(e.o.Opencode, "koinon-comment-audit"),
	} {
		if _, err := os.Stat(present); err != nil {
			t.Errorf("new migrated entry missing: %s (%v)", present, err)
		}
	}
}

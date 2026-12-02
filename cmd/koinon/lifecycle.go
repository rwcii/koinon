package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/install"
	"github.com/rwcii/koinon/internal/library"
	"github.com/rwcii/koinon/internal/mcp"
	"github.com/rwcii/koinon/internal/platform"
	"github.com/rwcii/koinon/internal/setup"
	"github.com/rwcii/koinon/internal/upgrade"
)

// version and commit are set at build time by the release workflow:
// -ldflags "-X main.version=v1.2.3 -X main.commit=SHA".
var (
	version = "dev"
	commit  = ""
)

// lifecycleCode turns an error whose message starts with its fixed code ("capacity: …")
// into a refusal with that code.
var lifecycleCode = regexp.MustCompile(`^([a-z][a-z_]+): `)

func coded(err error) error {
	if err == nil {
		return nil
	}
	var refusal core.Refusal
	if errors.As(err, &refusal) {
		return usageError{refusal.Code, err.Error()}
	}
	if m := lifecycleCode.FindStringSubmatch(err.Error()); m != nil {
		return usageError{m[1], err.Error()}
	}
	return err
}

func printJSON(out io.Writer, v any) error {
	e := json.NewEncoder(out)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

var releaseCheckURL = "https://api.github.com/repos/rwcii/koinon/releases/latest"

func versionCommand(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("version", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	check := flags.Bool("check", false, "check GitHub for a newer published release")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return usageError{"invalid_request", "use koinon version [--check]"}
	}
	revision := commit
	if revision == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					revision = s.Value
				}
			}
		}
	}
	catalog, err := library.Embedded(version)
	if err != nil {
		return fmt.Errorf("catalog: %w", err)
	}
	payload := map[string]any{"catalog_digest": catalog.Digest, "version": version, "commit": revision, "go": runtime.Version(),
		"os": runtime.GOOS, "arch": runtime.GOARCH, "mcp_resume": strconv.Itoa(mcp.ResumeVersion)}
	if *check {
		latest, err := latestPublishedRelease(ctx)
		if err != nil {
			return usageError{"release_check_failed", err.Error()}
		}
		payload["latest_release"] = latest
		payload["update_available"] = releaseUpdateAvailable(version, latest)
	}
	return printJSON(out, payload)
}

func latestPublishedRelease(ctx context.Context) (string, error) {
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, releaseCheckURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "koinon/"+version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("release check returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(data, &release); err != nil || strings.TrimSpace(release.TagName) == "" {
		return "", errors.New("release check returned no tag_name")
	}
	return strings.TrimSpace(release.TagName), nil
}

// enrichStatus adds the invoked CLI's version and, when it differs from the running
// daemon's version, sets version_mismatch and next_step (#782).
func enrichStatus(ctx context.Context, raw []byte, cliVersion string, nextStep func(context.Context) string) []byte {
	var status map[string]any
	if err := json.Unmarshal(raw, &status); err != nil || status == nil {
		return raw
	}
	status["cli_version"] = cliVersion
	daemonVersion, _ := status["version"].(string)
	if daemonVersion != "" && cliVersion != "" && daemonVersion != cliVersion {
		status["version_mismatch"] = true
		step := ""
		if nextStep != nil {
			step = nextStep(ctx)
		}
		if step == "" {
			step = "koinon install --plan"
		}
		status["next_step"] = step
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		return raw
	}
	return encoded
}

// releaseUpdateAvailable reports whether latestRelease has strictly higher SemVer 2.0.0
// precedence than localVersion (#782). Development or non-semver builds return false so
// local builds are not falsely ordered against published releases.
func releaseUpdateAvailable(localVersion, latestRelease string) bool {
	cmp, ok := compareSemver(localVersion, latestRelease)
	return ok && cmp < 0
}

type semver struct {
	major, minor, patch int
	prerelease          []string
}

func parseSemver(raw string) (semver, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if s == "" {
		return semver{}, false
	}
	if corePart, _, ok := strings.Cut(s, "+"); ok {
		s = corePart
	}
	var pre []string
	if corePart, prePart, ok := strings.Cut(s, "-"); ok {
		if prePart == "" {
			return semver{}, false
		}
		pre = strings.Split(prePart, ".")
		for _, id := range pre {
			if id == "" {
				return semver{}, false
			}
		}
		s = corePart
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	nums := make([]int, 3)
	for i, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return semver{}, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return semver{}, false
		}
		nums[i] = n
	}
	return semver{major: nums[0], minor: nums[1], patch: nums[2], prerelease: pre}, true
}

func compareSemver(a, b string) (int, bool) {
	va, okA := parseSemver(a)
	vb, okB := parseSemver(b)
	if !okA || !okB {
		return 0, false
	}
	for _, pair := range [][2]int{{va.major, vb.major}, {va.minor, vb.minor}, {va.patch, vb.patch}} {
		if pair[0] < pair[1] {
			return -1, true
		}
		if pair[0] > pair[1] {
			return 1, true
		}
	}
	switch {
	case len(va.prerelease) == 0 && len(vb.prerelease) == 0:
		return 0, true
	case len(va.prerelease) == 0:
		return 1, true
	case len(vb.prerelease) == 0:
		return -1, true
	}
	for i := 0; i < len(va.prerelease) && i < len(vb.prerelease); i++ {
		if va.prerelease[i] == vb.prerelease[i] {
			continue
		}
		na, errA := strconv.Atoi(va.prerelease[i])
		nb, errB := strconv.Atoi(vb.prerelease[i])
		switch {
		case errA == nil && errB == nil:
			if na < nb {
				return -1, true
			}
			return 1, true
		case errA == nil:
			return -1, true
		case errB == nil:
			return 1, true
		case va.prerelease[i] < vb.prerelease[i]:
			return -1, true
		default:
			return 1, true
		}
	}
	switch {
	case len(va.prerelease) < len(vb.prerelease):
		return -1, true
	case len(va.prerelease) > len(vb.prerelease):
		return 1, true
	default:
		return 0, true
	}
}

// statusNextStep reuses install.PlanSteps with the same inputs as `koinon install --plan`
// (Version, explicit --state-dir, Source/Homebrew opt, and system selection) to report the
// exact local command that resolves a binary-vs-daemon version mismatch (#782).
func statusNextStep(ctx context.Context, state string, stateGiven bool, address string) string {
	exe, err := os.Executable()
	if err != nil {
		return fallbackPlanCommand("", state, stateGiven)
	}
	return planMismatchStep(ctx, install.Options{
		Source:    exe,
		StateDir:  state,
		PlanState: stateGiven,
		Address:   address,
		Version:   version,
	})
}

// dashboardUpdatePlanStep wires the daemon's local update detector to the same install
// planner used by `koinon install --plan` (#782).
func dashboardUpdatePlanStep(state string, stateGiven bool, address string) func(context.Context, string, string) string {
	return func(ctx context.Context, candidate, candidateVersion string) string {
		return planMismatchStep(ctx, install.Options{
			Source:    candidate,
			StateDir:  state,
			PlanState: stateGiven,
			Address:   address,
			Version:   candidateVersion,
		})
	}
}

func planMismatchStep(ctx context.Context, o install.Options) string {
	plan, err := install.PlanSteps(ctx, o)
	if err == nil {
		for _, step := range plan.Steps {
			if resolvesMismatch(step.Reasons) {
				return step.Command
			}
		}
	}
	return fallbackPlanCommand(o.Source, o.StateDir, o.PlanState)
}

func resolvesMismatch(reasons []install.PlanReason) bool {
	for _, r := range reasons {
		switch r.Code {
		case "python_install", "not_installed", "binary_differs", "homebrew_link_differs", "no_current_daemon", "entry_needs_install":
			return true
		}
	}
	return false
}

func fallbackPlanCommand(source, state string, stateGiven bool) string {
	bin := "koinon"
	if source != "" {
		if opt := platform.HomebrewOpt(source); opt != "" {
			source = opt
		}
		bin = setup.ShellWord(source)
	}
	cmd := bin + " install --plan"
	if stateGiven && state != "" {
		cmd += " --state-dir " + setup.ShellWord(state)
	}
	return cmd
}

// planCommand prints the plan's commands, one per line, or that the installation is current
// (#551). The whole plan is checked before anything is printed, so a failed check prints no
// step.
func planCommand(ctx context.Context, o install.Options, out io.Writer) error {
	steps, err := install.Plan(ctx, o)
	if err != nil {
		return coded(err)
	}
	if len(steps) == 0 {
		_, err = fmt.Fprintln(out, install.Current)
		return err
	}
	_, err = fmt.Fprintln(out, strings.Join(steps, "\n"))
	return err
}

// planJSONCommand prints the plan with the reason for each step as one JSON object (#745).
// A failed check prints no plan and returns the same coded error as the text form.
func planJSONCommand(ctx context.Context, o install.Options, out io.Writer) error {
	result, err := install.PlanSteps(ctx, o)
	if err != nil {
		return coded(err)
	}
	return printJSON(out, struct {
		OK bool `json:"ok"`
		install.PlanResult
	}{true, result})
}

// repositories parses --repository KEY=PATH values.
func repositories(values []string) (map[string]string, error) {
	result := map[string]string{}
	for _, v := range values {
		key, path, ok := strings.Cut(v, "=")
		if !ok || key == "" || path == "" {
			return nil, usageError{"invalid_request", "--repository takes KEY=PATH"}
		}
		result[key] = path
	}
	return result, nil
}

// lifecycleCommand runs install, uninstall, import and upgrade (sprint chunk 11).
func lifecycleCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	prefix := flags.String("prefix", "", "Go installation prefix")
	state := flags.String("state-dir", "", "private Go state directory")
	var agents, repos repeated
	switch args[0] {
	case "install", "uninstall", "upgrade":
		flags.Var(&agents, "agent", "agent family to set up or remove; repeatable")
	}
	var noStart, system, plan, planJSON, fromPython, verify, status *bool
	var from, pythonPrefix, python *string
	var port *int
	var dashboardAddress *string
	switch args[0] {
	case "install":
		port = flags.Int("port", 0, "loopback port of the daemon and dashboard; kept by later installs")
		dashboardAddress = flags.String("dashboard-address", "", "optional dashboard HTTPS HOST:PORT, or none; kept by later installs")
		noStart = flags.Bool("no-start", false, "write the service without starting it")
		system = flags.Bool("system", false, "macOS: run the daemon as a LaunchDaemon that survives logout; asks sudo")
		plan = flags.Bool("plan", false, "print the commands that this installation still needs; change nothing")
		planJSON = flags.Bool("json", false, "with --plan: print the plan and the reason for each step as JSON")
	case "import":
		from = flags.String("from", "", "Python-era state root")
		verify = flags.Bool("verify", false, "compare the sources with the Go state; change nothing")
	case "upgrade":
		fromPython = flags.Bool("from-python", false, "upgrade from the Python runtime")
		python = flags.String("python", "", "interpreter that runs the installed uninstall.py")
		status = flags.Bool("status", false, "print the upgrade journal; change nothing")
	}
	if args[0] == "import" || args[0] == "upgrade" {
		pythonPrefix = flags.String("python-prefix", "", "Python-era installation prefix")
		flags.Var(&repos, "repository", "KEY=PATH repository of a memory store; repeatable")
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return usageError{"invalid_request", "invalid " + args[0] + " options; use koinon --help"}
	}
	switch args[0] {
	case "install":
		given, other := false, false
		flags.Visit(func(f *flag.Flag) {
			given = given || f.Name == "port"
			other = other || (f.Name != "plan" && f.Name != "json" && f.Name != "prefix" && f.Name != "state-dir")
		})
		if *planJSON && !*plan {
			return usageError{"invalid_request", "--json needs --plan"}
		}
		if *plan {
			if other {
				return usageError{"invalid_request", "--plan takes only --json, --prefix and --state-dir"}
			}
			o := install.Options{Prefix: *prefix, StateDir: *state, Version: version}
			flags.Visit(func(f *flag.Flag) {
				o.PlanPrefix = o.PlanPrefix || f.Name == "prefix"
				o.PlanState = o.PlanState || f.Name == "state-dir"
			})
			if *planJSON {
				return planJSONCommand(ctx, o, out)
			}
			return planCommand(ctx, o, out)
		}
		if given && !core.ValidPort(*port) {
			return usageError{"invalid_request", "--port takes a port from 1 to 65535"}
		}
		var dashboardGiven bool
		flags.Visit(func(f *flag.Flag) { dashboardGiven = dashboardGiven || f.Name == "dashboard-address" })
		if dashboardGiven && *dashboardAddress == "" {
			return usageError{"dashboard_address_invalid", "--dashboard-address takes HOST:PORT or none"}
		}
		// The report shows what was done also when a later step failed.
		o := install.Options{Prefix: *prefix, StateDir: *state, Port: *port, Agents: agents, NoStart: *noStart, System: *system, Version: version}
		o.DashboardAddress = *dashboardAddress
		// At a terminal, install reviews the families and asks what to set up (#449), and a
		// first install asks where the dashboard opens (#624). One reader serves them all.
		if t := openTerminal(ctx, in, os.Stderr); t != nil {
			o.Ask, o.Line, o.NewSecret, o.Tell = ask(t.in, os.Stderr), t.line, t.newSecret, os.Stderr
			o.RemoteEnable = installRemoteEnable(t)
		}
		r, err := install.Install(ctx, o)
		printJSON(out, r)
		// The step after a restart is also on the terminal, outside the report (#619).
		if r.RestartStep != "" {
			fmt.Fprintln(os.Stderr, "ACTION REQUIRED after a restart: "+r.RestartStep)
		}
		return coded(err)
	case "uninstall":
		r, err := install.Uninstall(ctx, install.Options{Prefix: *prefix, StateDir: *state, Agents: agents})
		printJSON(out, r)
		return coded(err)
	case "import":
		mapping, err := repositories(repos)
		if err != nil {
			return err
		}
		r, err := upgrade.Import(ctx, upgrade.ImportOptions{From: *from, PythonPrefix: *pythonPrefix, StateDir: *state,
			Repositories: mapping, Verify: *verify})
		if err == nil {
			err = printJSON(out, r)
		}
		return coded(err)
	}
	if *status {
		root := *state
		if root == "" {
			var err error
			if root, err = platform.DefaultStateDir(); err != nil {
				return err
			}
		}
		j, err := upgrade.Status(root)
		if err != nil {
			return coded(err)
		}
		return printJSON(out, map[string]any{"ok": true, "journal": j})
	}
	if !*fromPython {
		return usageError{"invalid_request", "use koinon upgrade --from-python"}
	}
	mapping, err := repositories(repos)
	if err != nil {
		return err
	}
	r, err := upgrade.Run(ctx, upgrade.Options{PythonPrefix: *pythonPrefix, GoPrefix: *prefix, StateDir: *state,
		Agents: agents, Repositories: mapping, Python: *python})
	printJSON(out, r)
	return coded(err)
}

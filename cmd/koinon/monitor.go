package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
)

// monitorCommand manages a session's push-monitor subscriptions:
//
//	koinon monitor team start [--kinds K,...] [--member-kinds MEMBER=K,...] [MEMBER ...] --as FAMILY:ID
//	koinon monitor team stop --as FAMILY:ID
//	koinon monitor pr start [--kinds K,...] OWNER/REPO NUMBER --as FAMILY:ID
//	koinon monitor pr stop OWNER/REPO NUMBER --as FAMILY:ID
//	koinon monitor list --as FAMILY:ID
//	koinon monitor reset --as FAMILY:ID
func monitorCommand(ctx context.Context, args []string, out io.Writer) error {
	// Parse before the state directory so a usage error does not depend on XDG_STATE_HOME.
	req, flags, err := parseMonitorCommand(args, "")
	if err != nil {
		return err
	}
	if !stateDirGiven(flags) {
		root, err := platform.DefaultStateDir()
		if err != nil {
			return err
		}
		if err := flags.Set("state-dir", root); err != nil {
			return err
		}
	}
	if err := resolveAddress(flags); err != nil {
		return err
	}
	state := flags.Lookup("state-dir").Value.String()
	address := flags.Lookup("address").Value.String()
	secret, err := core.ClientSecret(state, address)
	if err != nil {
		return err
	}
	data, err := core.Call(ctx, address, secret, "/v1/monitor", req)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(data))
	return err
}

type monitorMemberKindsFlag []string

func (f *monitorMemberKindsFlag) String() string { return strings.Join(*f, ";") }
func (f *monitorMemberKindsFlag) Set(v string) error {
	*f = append(*f, v)
	return nil
}

// parseMonitorCommand builds the monitor request. It does not open the state
// directory or call the daemon. stateDefault is the --state-dir default.
func parseMonitorCommand(args []string, stateDefault string) (core.MonitorRequest, *flag.FlagSet, error) {
	const usage = "use koinon monitor team start [--kinds K,...] [--member-kinds MEMBER=K,...] [MEMBER ...] or team stop, monitor pr start [--kinds K,...] OWNER/REPO NUMBER or pr stop OWNER/REPO NUMBER, monitor list, or monitor reset"
	if len(args) == 0 {
		return core.MonitorRequest{}, nil, usageError{"invalid_request", usage}
	}
	sub, rest := args[0], args[1:]
	if sub != "team" && sub != "pr" && sub != "list" && sub != "reset" {
		return core.MonitorRequest{}, nil, usageError{"invalid_request", usage}
	}
	flags := flag.NewFlagSet("monitor "+sub, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String("state-dir", stateDefault, "private Go state directory")
	addressFlag(flags)
	as := flags.String("as", "", "calling session as FAMILY:ID")
	kindsFlag := flags.String("kinds", "", "comma-separated alert kinds to subscribe to")
	var memberKindsFlags monitorMemberKindsFlag
	flags.Var(&memberKindsFlags, "member-kinds", "per-member alert kind override as MEMBER=K1,K2 (repeatable)")
	var operands []string
	for {
		if err := flags.Parse(rest); err != nil {
			return core.MonitorRequest{}, nil, usageError{"invalid_request", err.Error()}
		}
		if flags.NArg() == 0 {
			break
		}
		operands, rest = append(operands, flags.Arg(0)), flags.Args()[1:]
	}
	family, id, found := strings.Cut(*as, ":")
	if !found || family == "" || id == "" {
		return core.MonitorRequest{}, nil, usageError{"invalid_request", "--as must name the calling session as FAMILY:ID"}
	}
	req := core.MonitorRequest{Caller: core.Key{Family: family, ID: id}}
	var kinds []string
	if strings.TrimSpace(*kindsFlag) != "" {
		for _, part := range strings.Split(*kindsFlag, ",") {
			kinds = append(kinds, strings.TrimSpace(part))
		}
	}
	var memberKinds map[string][]string
	if len(memberKindsFlags) > 0 {
		memberKinds = make(map[string][]string, len(memberKindsFlags))
		for _, spec := range memberKindsFlags {
			member, rawKinds, ok := strings.Cut(spec, "=")
			member = strings.TrimSpace(member)
			if !ok || member == "" || strings.TrimSpace(rawKinds) == "" {
				return core.MonitorRequest{}, nil, usageError{"invalid_request", "--member-kinds must be MEMBER=K1,K2"}
			}
			if _, dup := memberKinds[member]; dup {
				return core.MonitorRequest{}, nil, usageError{"invalid_request", "duplicate --member-kinds for " + member}
			}
			var parsed []string
			for _, part := range strings.Split(rawKinds, ",") {
				parsed = append(parsed, strings.TrimSpace(part))
			}
			memberKinds[member] = parsed
		}
	}
	switch sub {
	case "list":
		if len(operands) != 0 || len(kinds) != 0 || len(memberKinds) != 0 {
			return core.MonitorRequest{}, nil, usageError{"invalid_request", usage}
		}
		req.Action = "list"
	case "reset":
		if len(operands) != 0 || len(kinds) != 0 || len(memberKinds) != 0 {
			return core.MonitorRequest{}, nil, usageError{"invalid_request", usage}
		}
		req.Action = "reset"
	case "team":
		if len(operands) < 1 || (operands[0] != "start" && operands[0] != "stop") || (operands[0] == "stop" && (len(operands) != 1 || len(kinds) != 0 || len(memberKinds) != 0)) {
			return core.MonitorRequest{}, nil, usageError{"invalid_request", usage}
		}
		req.Action, req.Kind = operands[0], "team"
		if operands[0] == "start" {
			req.Members = append([]string(nil), operands[1:]...)
			req.Kinds = kinds
			req.MemberKinds = memberKinds
		}
	case "pr":
		if len(operands) != 3 || (operands[0] != "start" && operands[0] != "stop") || (operands[0] == "stop" && len(kinds) != 0) || len(memberKinds) != 0 {
			return core.MonitorRequest{}, nil, usageError{"invalid_request", usage}
		}
		pr, err := strconv.Atoi(operands[2])
		if err != nil || pr <= 0 {
			return core.MonitorRequest{}, nil, usageError{"invalid_request", "PR number must be a positive integer"}
		}
		req.Action, req.Kind, req.Repo, req.PR = operands[0], "pr", operands[1], pr
		if operands[0] == "start" {
			req.Kinds = kinds
		}
	}
	return req, flags, nil
}

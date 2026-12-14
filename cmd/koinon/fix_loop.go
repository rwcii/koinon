package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
)

// fixLoopCommand manages deterministic daemon fix-loop tracking (#1043):
//
//	koinon fix-loop record [--repo REPO] --item ITEM --head SHA --source SRC --verdict pass|reject|pending|infra_error [--severity high|medium|low|unknown] [--summary TEXT] [--files F1,F2] [--as FAMILY:ID]
//	koinon fix-loop status [--repo REPO] [--item ITEM] [--as FAMILY:ID]
//	koinon fix-loop release [--repo REPO] --item ITEM --reason TEXT [--as FAMILY:ID]
func fixLoopCommand(ctx context.Context, args []string, out io.Writer) error {
	path, payload, flags, err := parseFixLoopCommand(args, "")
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
	data, err := core.Call(ctx, address, secret, path, payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(data))
	return err
}

func parseOptionalAs(raw string) (core.Key, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return core.Key{}, nil
	}
	family, id, found := strings.Cut(s, ":")
	if !found || family == "" || id == "" {
		return core.Key{}, usageError{"invalid_request", "--as must name the calling session as FAMILY:ID"}
	}
	return core.Key{Family: family, ID: id}, nil
}

func parseFixLoopCommand(args []string, stateDefault string) (string, any, *flag.FlagSet, error) {
	const usage = "use koinon fix-loop record|status|release"
	if len(args) == 0 {
		return "", nil, nil, usageError{"invalid_request", usage}
	}
	sub, rest := args[0], args[1:]
	flags := flag.NewFlagSet("fix-loop "+sub, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String("state-dir", stateDefault, "private Go state directory")
	addressFlag(flags)
	as := flags.String("as", "", "calling session as FAMILY:ID (derives --repo when omitted; records actor on release/clear)")
	repo := flags.String("repo", "", "canonical absolute repository path (git common dir)")
	item := flags.String("item", "", "item key (branch name, e.g. feat/1043-fix-loop-detection)")

	switch sub {
	case "record":
		head := flags.String("head", "", "40-hex commit SHA")
		source := flags.String("source", "", "review source (preflight, peer-review, refusal-review, review_passed, pr_merged, pr_closed, observer)")
		verdict := flags.String("verdict", "", "pass, reject, pending, or infra_error")
		severity := flags.String("severity", "", "optional severity: high, medium, low, or unknown")
		summary := flags.String("summary", "", "optional bounded finding summary")
		filesFlag := flags.String("files", "", "comma-separated touched file paths")
		if err := flags.Parse(rest); err != nil {
			return "", nil, nil, usageError{"invalid_request", err.Error()}
		}
		if flags.NArg() != 0 {
			return "", nil, nil, usageError{"invalid_request", "fix-loop record takes no positional arguments"}
		}
		caller, err := parseOptionalAs(*as)
		if err != nil {
			return "", nil, nil, err
		}
		hasCaller := caller.Family != "" && caller.ID != ""
		if (strings.TrimSpace(*repo) == "" && !hasCaller) || strings.TrimSpace(*item) == "" || strings.TrimSpace(*head) == "" ||
			strings.TrimSpace(*source) == "" || strings.TrimSpace(*verdict) == "" {
			return "", nil, nil, usageError{"invalid_request", "fix-loop record requires --repo (or --as FAMILY:ID), --item, --head, --source, and --verdict"}
		}
		var files []string
		if strings.TrimSpace(*filesFlag) != "" {
			for _, part := range strings.Split(*filesFlag, ",") {
				f := strings.TrimSpace(part)
				if f == "" || len(f) > 256 {
					continue
				}
				files = append(files, f)
				if len(files) >= 32 {
					break
				}
			}
		}
		summaryText := strings.TrimSpace(*summary)
		if len(summaryText) > 512 {
			summaryText = summaryText[:512]
		}
		return "/v1/fix-loop/record", core.FixLoopRecordRequest{
			Caller:       caller,
			Repository:   strings.TrimSpace(*repo),
			ItemKey:      strings.TrimSpace(*item),
			HeadSHA:      strings.TrimSpace(*head),
			Source:       strings.TrimSpace(*source),
			Verdict:      strings.TrimSpace(*verdict),
			Severity:     strings.TrimSpace(*severity),
			Summary:      summaryText,
			TouchedFiles: files,
		}, flags, nil

	case "status":
		if err := flags.Parse(rest); err != nil {
			return "", nil, nil, usageError{"invalid_request", err.Error()}
		}
		if flags.NArg() != 0 {
			return "", nil, nil, usageError{"invalid_request", "fix-loop status takes no positional arguments"}
		}
		caller, err := parseOptionalAs(*as)
		if err != nil {
			return "", nil, nil, err
		}
		if strings.TrimSpace(*item) != "" && strings.TrimSpace(*repo) == "" && (caller.Family == "" || caller.ID == "") {
			return "", nil, nil, usageError{"invalid_request", "fix-loop status --item requires --repo or --as FAMILY:ID"}
		}
		return "/v1/fix-loop/status", core.FixLoopStatusRequest{
			Caller:     caller,
			Repository: strings.TrimSpace(*repo),
			ItemKey:    strings.TrimSpace(*item),
		}, flags, nil

	case "release":
		reason := flags.String("reason", "", "reason for clearing the fix-loop streak")
		if err := flags.Parse(rest); err != nil {
			return "", nil, nil, usageError{"invalid_request", err.Error()}
		}
		if flags.NArg() != 0 {
			return "", nil, nil, usageError{"invalid_request", "fix-loop release takes no positional arguments"}
		}
		caller, err := parseOptionalAs(*as)
		if err != nil {
			return "", nil, nil, err
		}
		hasCaller := caller.Family != "" && caller.ID != ""
		if (strings.TrimSpace(*repo) == "" && !hasCaller) || strings.TrimSpace(*item) == "" || strings.TrimSpace(*reason) == "" {
			return "", nil, nil, usageError{"invalid_request", "fix-loop release requires --repo (or --as FAMILY:ID), --item, and --reason"}
		}
		return "/v1/fix-loop/release", core.FixLoopReleaseRequest{
			Caller:     caller,
			Repository: strings.TrimSpace(*repo),
			ItemKey:    strings.TrimSpace(*item),
			Reason:     strings.TrimSpace(*reason),
		}, flags, nil

	default:
		return "", nil, nil, usageError{"invalid_request", usage}
	}
}

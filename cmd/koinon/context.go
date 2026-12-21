package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"strconv"

	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/platform"
)

// contextCommand reads and changes the context-cycle settings from the command line (#391):
// the family mode and threshold, a session's Enable and a session's own threshold. The
// daemon records each change in the audit log with the origin "cli".
func contextCommand(ctx context.Context, args []string, out io.Writer) error {
	operands := map[string]int{"show": 0, "set": 1, "enable": 1, "disable": 1, "threshold": 2, "model": 2}
	const ops = "use koinon context show, set, enable, disable, threshold or model"
	if len(args) == 0 {
		return usageError{"invalid_request", ops}
	}
	op, rest := args[0], args[1:]
	want, known := operands[op]
	if !known {
		return usageError{"invalid_request", ops}
	}
	root, err := platform.DefaultStateDir()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("context "+op, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	state := flags.String("state-dir", root, "private Go state directory")
	address := addressFlag(flags)
	var mode *string
	var threshold *int64
	var asJSON *bool
	var pickupPeer *string
	var pickupBase, pickupWindow *int64
	switch op {
	case "show":
		asJSON = flags.Bool("json", false, "print the daemon's JSON reply")
		pickupPeer = flags.String("pickup-peer", "", "peer whose pickup headroom to check")
		pickupBase = flags.Int64("pickup-base-tokens", 0, "measured tokens before pickup for that peer")
		pickupWindow = flags.Int64("pickup-window-tokens", 0, "measured effective context window")
	case "set":
		mode = flags.String("mode", "", "observe, native_compaction (codex only) or handoff_cycle")
		threshold = flags.Int64("threshold", 0, "percent of the context limit, 1 to 100")
	}
	// Flags may come before or after the operands.
	var operandList []string
	for {
		if err := flags.Parse(rest); err != nil {
			return usageError{"invalid_request", err.Error()}
		}
		if flags.NArg() == 0 {
			break
		}
		operandList, rest = append(operandList, flags.Arg(0)), flags.Args()[1:]
	}
	if len(operandList) != want {
		return usageError{"invalid_request", "koinon context " + op + " takes " + strconv.Itoa(want) + " operand(s); see koinon --help"}
	}
	if err := resolveAddress(flags); err != nil {
		return err
	}
	secret, err := core.ClientSecret(*state, *address)
	if err != nil {
		return err
	}
	var path string
	body := map[string]any{}
	switch op {
	case "show":
	case "set":
		set := map[string]bool{}
		flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
		if !set["mode"] || !set["threshold"] {
			return usageError{"invalid_request", "koinon context set needs --mode and --threshold"}
		}
		path, body["family"], body["mode"], body["threshold"] = "/v1/context/set", operandList[0], *mode, *threshold
	case "enable", "disable":
		path, body["peer"], body["enabled"] = "/v1/context/enable", operandList[0], op == "enable"
	case "threshold":
		value := int64(0)
		if operandList[1] != "family" {
			n, err := strconv.ParseInt(operandList[1], 10, 64)
			if err != nil || n < 1 || n > 100 {
				return usageError{"invalid_request", "the threshold is a percent from 1 to 100, or family"}
			}
			value = n
		}
		path, body["peer"], body["threshold"] = "/v1/context/threshold", operandList[0], value
	case "model":
		value := int64(0)
		if operandList[1] != "family" {
			n, err := strconv.ParseInt(operandList[1], 10, 64)
			if err != nil || n < 1 || n > 100 {
				return usageError{"invalid_request", "the threshold is a percent from 1 to 100, or family"}
			}
			value = n
		}
		path, body["model"], body["threshold"] = "/v1/context/model-threshold", operandList[0], value
	}
	if op == "show" {
		if *pickupBase < 0 || *pickupBase > 1<<53-1 || *pickupWindow < 0 || *pickupWindow > 1<<53-1 ||
			((*pickupPeer == "") != (*pickupBase == 0)) || (*pickupWindow != 0 && *pickupPeer == "") {
			return usageError{"invalid_request", "use --pickup-peer PEER and --pickup-base-tokens N together, with optional --pickup-window-tokens N"}
		}
		return showContext(ctx, *address, secret, *asJSON, *pickupPeer, *pickupBase, *pickupWindow, out)
	}
	data, err := core.Call(ctx, *address, secret, path, body)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(data))
	return err
}

// contextShow is the reply of /v1/context/show.
type contextShow struct {
	Families       []core.ContextFamilyPolicy `json:"families"`
	Models         []core.ContextModelPolicy  `json:"models,omitempty"`
	WindowShrinks  []core.WindowShrink        `json:"window_shrinks,omitempty"`
	Sessions       []core.ContextSessionView  `json:"sessions"`
	NextAfter      string                     `json:"next_after,omitempty"`
	PickupHeadroom *pickupHeadroom            `json:"pickup_headroom,omitempty"`
}

type pickupHeadroom struct {
	Peer            string `json:"peer"`
	RequiredTokens  int64  `json:"required_tokens"`
	ThresholdTokens int64  `json:"threshold_tokens,omitempty"`
	WindowSource    string `json:"window_source,omitempty"`
	Stale           bool   `json:"stale,omitempty"`
	State           string `json:"state"`
}

func checkPickupHeadroom(sessions []core.ContextSessionView, peer string, base, measuredWindow int64) pickupHeadroom {
	result := pickupHeadroom{Peer: peer, RequiredTokens: base + core.PickupBudgetTokens, State: "peer_not_found"}
	for _, session := range sessions {
		if session.Peer != peer {
			continue
		}
		window := measuredWindow
		if window > 0 {
			result.WindowSource = "measured"
		} else if session.UsedPercent != nil {
			if session.OccupiedTokens != nil && *session.UsedPercent > 0 {
				estimate := math.Round(100 * float64(*session.OccupiedTokens) / *session.UsedPercent)
				if estimate > 0 && estimate <= 1<<53-1 {
					window = int64(estimate)
					result.WindowSource = "estimated_from_usage"
				}
			}
		} else if session.LimitTokens != nil && *session.LimitTokens > 0 {
			window = *session.LimitTokens
			result.WindowSource = "reported"
		}
		if window == 0 {
			result.State = "window_unknown"
			return result
		}
		if result.WindowSource != "measured" && session.ObservationStale {
			result.Stale = true
		}
		// Round up to the first token count that reaches the threshold.
		result.ThresholdTokens = (window/100)*session.Threshold + ((window%100)*session.Threshold+99)/100
		result.State = "fits"
		if result.RequiredTokens >= result.ThresholdTokens {
			result.State = "at_or_above_threshold"
		}
		return result
	}
	return result
}

// showContext reads every page of the active sessions and prints them together.
func showContext(ctx context.Context, address, secret string, asJSON bool, pickupPeer string, pickupBase, pickupWindow int64, out io.Writer) error {
	var all contextShow
	after := ""
	for {
		data, err := core.Call(ctx, address, secret, "/v1/context/show", map[string]any{"after": after})
		if err != nil {
			return err
		}
		var page contextShow
		if err := json.Unmarshal(data, &page); err != nil {
			return err
		}
		all.Families = page.Families
		all.Models = page.Models
		all.WindowShrinks = page.WindowShrinks
		all.Sessions = append(all.Sessions, page.Sessions...)
		if page.NextAfter == "" {
			break
		}
		after = page.NextAfter
	}
	if pickupPeer != "" {
		headroom := checkPickupHeadroom(all.Sessions, pickupPeer, pickupBase, pickupWindow)
		all.PickupHeadroom = &headroom
	}
	if asJSON {
		data, err := json.Marshal(all)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(data))
		return err
	}
	return printContext(out, all)
}

// printContext prints the show reply as two short tables.
func printContext(out io.Writer, reply contextShow) error {
	fmt.Fprintln(out, "FAMILY      MODE               THRESHOLD")
	for _, f := range reply.Families {
		line := fmt.Sprintf("%-11s %-18s %d%%", f.Family, f.Mode, f.Threshold)
		if f.Error != "" {
			line += " (stored value not applied: " + f.Error + ")"
		}
		fmt.Fprintln(out, line)
	}
	if len(reply.Models) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "MODEL                            THRESHOLD")
		for _, m := range reply.Models {
			fmt.Fprintf(out, "%-32s %d%%\n", m.Model, m.Threshold)
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "SESSION                          FAMILY      HANDOFF  THRESHOLD       STATE")
	for _, s := range reply.Sessions {
		enabled := "off"
		if s.Enabled {
			enabled = "on"
		}
		state := s.Reason
		switch {
		case s.Dialog != nil:
			state = "cycle " + s.CycleState + ": a native dialog waits (Sessions page or the session's pane)"
		case s.CycleState != "":
			state = "cycle " + s.CycleState
			if s.CycleReason != "" {
				state += " (" + s.CycleReason + ")"
			}
		case !s.Available:
			state = "unavailable: " + s.Unavailable
		case s.Eligible:
			state = "threshold reached"
		}
		if s.CycleState != "" && s.Unavailable == "probe_timeout" {
			state += " (probe_timeout)"
		}
		_, err := fmt.Fprintf(out, "%-32s %-11s %-8s %-15s %s\n", s.Peer, s.Family, enabled,
			fmt.Sprintf("%d%% (%s)", s.Threshold, s.ThresholdSource), state)
		if err != nil {
			return err
		}
	}
	if h := reply.PickupHeadroom; h != nil {
		fmt.Fprintf(out, "\nPickup %s: %d tokens with the pickup budget", h.Peer, h.RequiredTokens)
		if h.ThresholdTokens > 0 {
			stale := ""
			if h.Stale {
				stale = ", stale observation"
			}
			fmt.Fprintf(out, ", threshold %d (%s window%s)", h.ThresholdTokens, h.WindowSource, stale)
		}
		fmt.Fprintf(out, " — %s\n", h.State)
	}
	if len(reply.WindowShrinks) > 0 {
		fmt.Fprintln(out)
		for _, sh := range reply.WindowShrinks {
			model := sh.Model
			if model == "" {
				model = sh.Family
			}
			fmt.Fprintf(out, "Effective context window shrink (%s): ~%d effective tokens vs %d reported (%.1f%% at %d tokens)\n",
				model, sh.EffectiveTokens, sh.ReportedTokens, sh.UsedPercent, sh.OccupiedTokens)
		}
	}
	return nil
}

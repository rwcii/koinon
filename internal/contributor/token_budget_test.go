package contributor

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rwcii/koinon/agents/skills"
	"github.com/rwcii/koinon/internal/core"
	"github.com/rwcii/koinon/internal/mcp"
	"github.com/rwcii/koinon/internal/setup"
)

// baseFixedBytes is the four-part session load at develop
// 3a81441369cbcb9f1bc0b660c7e4353010c44300: instructions 1010, tool list 50770,
// installed skill listings 10873, plus that family's default guide.
var baseFixedBytes = map[string]int{
	"claude":   104443,
	"codex":    104818,
	"agy":      105548,
	"opencode": 103129,
	"grok":     103649,
	"deepseek": 104687,
}

// baseCycleBytes is one managed cycle at the same commit: the handoff skill, the fixed
// load, the orient reply and the pickup skill. That orient reply used the directory
// /tmp/koinon-915-cycle. This test now uses /tmp/koinon915 plus 8 hex digits, so these
// constants are not what a run of this file produces.
var baseCycleBytes = map[string]int{
	"claude":   124473,
	"codex":    124848,
	"agy":      125578,
	"opencode": 123159,
	"grok":     123679,
	"deepseek": 125677,
}

// TestTokenLoadBudgets keeps the fixed session text at 60% of the sprint base and one
// managed cycle at 75% of its base (definition of done, Cost). The fixed total includes
// the family section, because the core tells every session to read it at startup. That
// section stops before the review-checkout procedure.
func TestTokenLoadBudgets(t *testing.T) {
	families := []string{"claude", "codex", "agy", "opencode", "grok", "deepseek"}
	guides := map[string]int{}
	familySections := map[string]int{}
	sections := map[string]string{}
	for _, family := range families {
		var guide bytes.Buffer
		if err := setup.Guide(family, &guide); err != nil {
			t.Fatal(err)
		}
		guides[family] = guide.Len()
		var familyText bytes.Buffer
		if err := setup.GuideSection(family, "family", &familyText); err != nil {
			t.Fatal(err)
		}
		familySections[family] = familyText.Len()
		if strings.Contains(familyText.String(), "### Review checkouts") {
			t.Fatalf("%s family section includes the review-checkout procedure", family)
		}
		var section bytes.Buffer
		if err := setup.GuideSection(family, "managed-cycle", &section); err != nil {
			t.Fatal(err)
		}
		sections[family] = section.String()
	}
	instructions, tools := sessionToolLoad(t)
	listings := listingBytes(t)
	handoff := skillFile(t, "handoff/SKILL.md")
	pickup := skillFile(t, "pickup/SKILL.md")
	orient := orientBytes(t, sections)
	for _, family := range families {
		fixed := guides[family] + familySections[family] + instructions + tools + listings
		// The orient reply includes the managed-cycle section, so that section is not added again.
		cycle := len(handoff) + fixed + orient[family] + len(pickup)
		t.Logf("%s guide=%d family=%d fixed=%d orient=%d cycle=%d", family, guides[family], familySections[family], fixed, orient[family], cycle)
		base := baseFixedBytes[family]
		if fixed*100 > base*60 {
			t.Errorf("%s fixed bytes %d exceed 60%% of base %d", family, fixed, base)
		}
		baseCycle := baseCycleBytes[family]
		if baseCycle == 0 || cycle*100 > baseCycle*75 {
			t.Errorf("%s cycle bytes %d exceed 75%% of base %d", family, cycle, baseCycle)
		}
	}
}

func sessionToolLoad(t *testing.T) (instructions, tools int) {
	t.Helper()
	const input = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"synthetic-client","version":"1"},"capabilities":{}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}` + "\n"
	var output bytes.Buffer
	if err := mcp.Serve(t.Context(), mcp.Config{}, strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		var reply struct {
			ID     int `json:"id"`
			Result struct {
				Instructions string `json:"instructions"`
				Tools        []any  `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &reply); err != nil {
			t.Fatalf("reply: %v", err)
		}
		if reply.ID == 1 {
			instructions = len(reply.Result.Instructions)
		}
		if reply.ID == 2 {
			raw, err := json.Marshal(reply.Result.Tools)
			if err != nil {
				t.Fatal(err)
			}
			tools = len(raw)
		}
	}
	if instructions == 0 || tools == 0 {
		t.Fatal("initialize or tools/list returned no text")
	}
	return instructions, tools
}

func listingBytes(t *testing.T) int {
	t.Helper()
	listed, err := core.TeamSkills()
	if err != nil {
		t.Fatal(err)
	}
	var total int
	for _, skill := range listed {
		total += len(skill.Content)
	}
	return total + len(core.PickupSkill())
}

func skillFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(skills.Source, name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// orientBytes is the JSON of context-cycle orient for a synthetic handoff directory.
// The directory name has a fixed length. os.MkdirTemp's decimal suffix does not.
// A platform that rewrites /tmp can still change the reply size.
func orientBytes(t *testing.T, sections map[string]string) map[string]int {
	t.Helper()
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join("/tmp", "koinon915"+hex.EncodeToString(buf[:]))
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	handoffDir := filepath.Join(repo, "_handoff", "deepseek")
	if err := os.MkdirAll(handoffDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(handoffDir, "progress.md"), []byte("# Progress\n- Goal: synthetic cycle.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(handoffDir, "2026-12-09-120000.md"), []byte("# Handoff\nGoal: synthetic cycle.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var current string
	root := filepath.Join(t.TempDir(), "state")
	daemon, err := core.Start(core.Config{
		StateDir: root,
		Listen:   []string{"127.0.0.1:0"},
		ManagedCycleGuide: func(string) string {
			return sections[current]
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { daemon.Close() })
	secret, err := core.ReadSecret(root)
	if err != nil {
		t.Fatal(err)
	}
	address := daemon.Addresses()[0]
	if _, err := core.Call(t.Context(), address, secret, "/v1/sessions/register", core.Registration{
		Family: "deepseek", ID: "synthetic-cycle", Directory: repo, TTLSeconds: 600,
	}); err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, family := range []string{"claude", "codex", "agy", "opencode", "grok", "deepseek"} {
		current = family
		raw, err := core.Call(t.Context(), address, secret, "/v1/cycles/orient", map[string]any{
			"caller": core.Key{Family: "deepseek", ID: "synthetic-cycle"},
		})
		if err != nil {
			t.Fatal(family, err)
		}
		if !bytes.Contains(raw, []byte("Managed cycle")) {
			t.Fatalf("%s orient lacks the managed-cycle section: %s", family, raw)
		}
		out[family] = len(raw)
	}
	return out
}

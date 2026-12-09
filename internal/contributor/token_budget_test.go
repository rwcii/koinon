package contributor

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

// TestTokenLoadBudgets fails when the fixed total or one managed cycle exceeds its base cap.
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
	names := map[string]struct{}{core.PickupSkillName: {}}
	var total int
	for _, skill := range listed {
		names[skill.Name] = struct{}{}
		total += len(skill.Content)
	}
	total += len(core.PickupSkill())
	discovered, err := discoveryListingBytes(root(t), names)
	if err != nil {
		t.Fatal(err)
	}
	return total + discovered
}

// sessionDiscoveryRoots are the project skill directories checked beside the installer entries.
var sessionDiscoveryRoots = []string{".claude/skills", ".agents/skills", ".codex/skills"}

// discoveryListingBytes reads each skill's frontmatter under sessionDiscoveryRoots.
// One file reached by more than one root counts once.
func discoveryListingBytes(repo string, installer map[string]struct{}) (int, error) {
	var seen []os.FileInfo
	seenNames := map[string]struct{}{}
	var total int
	for _, rel := range sessionDiscoveryRoots {
		path := filepath.Join(repo, filepath.FromSlash(rel))
		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return 0, err
		}
		if info.Mode()&os.ModeSymlink == 0 && !info.IsDir() {
			return 0, fmt.Errorf("%s is not a skill directory", rel)
		}
		followed, err := os.Stat(path)
		if err != nil {
			return 0, err
		}
		if !followed.IsDir() {
			return 0, fmt.Errorf("%s is not a skill directory", rel)
		}
		shared := false
		for _, prev := range seen {
			if os.SameFile(prev, followed) {
				shared = true
				break
			}
		}
		if shared {
			continue
		}
		seen = append(seen, followed)
		entries, err := os.ReadDir(path)
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			data, err := os.ReadFile(filepath.Join(path, entry.Name(), "SKILL.md"))
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return 0, err
			}
			name, listing, err := skillListEntry(data)
			if err != nil {
				return 0, fmt.Errorf("%s/%s: %w", rel, entry.Name(), err)
			}
			if _, ok := seenNames[name]; ok {
				return 0, fmt.Errorf("discovery skill %s is listed twice", name)
			}
			if _, ok := installer[name]; ok {
				return 0, fmt.Errorf("discovery skill %s duplicates an installed listing", name)
			}
			if _, ok := installer["koinon-"+name]; ok {
				return 0, fmt.Errorf("discovery skill %s duplicates installed koinon-%s", name, name)
			}
			seenNames[name] = struct{}{}
			total += len(listing)
		}
	}
	return total, nil
}

func skillListEntry(data []byte) (string, []byte, error) {
	const open = "---\n"
	if !bytes.HasPrefix(data, []byte(open)) {
		return "", nil, fmt.Errorf("skill listing has no frontmatter")
	}
	rest := data[len(open):]
	end := bytes.Index(rest, []byte("\n---"))
	if end < 0 {
		return "", nil, fmt.Errorf("skill listing frontmatter does not close")
	}
	closed := end + len("\n---")
	if closed < len(rest) && rest[closed] != '\n' {
		return "", nil, fmt.Errorf("skill listing frontmatter does not close")
	}
	var name string
	for _, line := range bytes.Split(rest[:end], []byte("\n")) {
		if bytes.HasPrefix(line, []byte("name:")) {
			name = strings.Trim(strings.TrimSpace(string(line[len("name:"):])), `"'`)
		}
	}
	if name == "" {
		return "", nil, fmt.Errorf("skill listing has no name")
	}
	return name, data[:len(open)+closed], nil
}

func TestDiscoveryListingBytes(t *testing.T) {
	t.Run("one shared tree", func(t *testing.T) {
		repo := t.TempDir()
		canonical := filepath.Join(repo, "agents", "skills", "beta")
		if err := os.MkdirAll(canonical, 0o755); err != nil {
			t.Fatal(err)
		}
		body := []byte("---\nname: beta\ndescription: one\n---\n\nprocedure\n")
		if err := os.WriteFile(filepath.Join(canonical, "SKILL.md"), body, 0o644); err != nil {
			t.Fatal(err)
		}
		_, listing, err := skillListEntry(body)
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{".claude", ".agents", ".codex"} {
			if err := os.Mkdir(filepath.Join(repo, dir), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../agents/skills", filepath.Join(repo, dir, "skills")); err != nil {
				t.Fatal(err)
			}
		}
		got, err := discoveryListingBytes(repo, map[string]struct{}{})
		if err != nil {
			t.Fatal(err)
		}
		if got != len(listing) {
			t.Fatalf("counted %d bytes; one listing is %d", got, len(listing))
		}
	})
	t.Run("installer name", func(t *testing.T) {
		repo := t.TempDir()
		dir := filepath.Join(repo, ".claude", "skills", "alpha")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		body := []byte("---\nname: alpha\ndescription: one\n---\n")
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), body, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := discoveryListingBytes(repo, map[string]struct{}{"koinon-alpha": {}}); err == nil {
			t.Fatal("accepted a bare name beside koinon-alpha")
		}
	})
	t.Run("two trees", func(t *testing.T) {
		repo := t.TempDir()
		body := []byte("---\nname: alpha\ndescription: one\n---\n")
		for _, rel := range []string{".claude/skills/alpha", ".agents/skills/alpha"} {
			dir := filepath.Join(repo, filepath.FromSlash(rel))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := discoveryListingBytes(repo, map[string]struct{}{}); err == nil {
			t.Fatal("accepted the same discovery name from two trees")
		}
	})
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

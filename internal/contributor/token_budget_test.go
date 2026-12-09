package contributor

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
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
// The 60% and 75% caps, and the separate review-checkout section, are the chunk 08 rows
// in docs/sprints/2026-12-06-unattended-agents/definition-of-done.md (#915). Chunk 08 item 2
// keeps those checkouts out of the startup family section.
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
		// Chunk 08 item 2 and the definition of done keep review checkouts out of this section (#915).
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
	listings := listingBytes(t) + discoveryListingBytes(t, root(t))
	handoff := skillFile(t, "handoff/SKILL.md")
	pickup := skillFile(t, "pickup/SKILL.md")
	orient := orientBytes(t, sections)
	for _, family := range families {
		fixed := guides[family] + familySections[family] + instructions + tools + listings
		// The orient reply includes the managed-cycle section, so that section is not added again.
		cycle := len(handoff) + fixed + orient[family] + len(pickup)
		t.Logf("%s guide=%d family=%d fixed=%d orient=%d cycle=%d", family, guides[family], familySections[family], fixed, orient[family], cycle)
		base := baseFixedBytes[family]
		// Chunk 08 definition of done: fixed load at most 60%, one managed cycle at most 75% (#915).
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

// discoveryListingBytes counts listing frontmatter for discovery roots that HEAD
// contains. One directory reached by more than one of those roots counts once.
// A bare name that matches an installed skill is still counted.
func discoveryListingBytes(t *testing.T, repo string) int {
	t.Helper()
	cmd := exec.Command("git", "ls-tree", "HEAD", "--", ".claude/skills", ".agents/skills", ".codex/skills")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	committed := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) == 2 {
			committed[parts[1]] = true
		}
	}
	total, err := countDiscoveryListings(repo, committed)
	if err != nil {
		t.Fatal(err)
	}
	return total
}

func countDiscoveryListings(root string, only map[string]bool) (int, error) {
	var seen []os.FileInfo
	total := 0
	for _, rel := range []string{".claude/skills", ".agents/skills", ".codex/skills"} {
		if only != nil && !only[rel] {
			continue
		}
		path := filepath.Join(root, rel)
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return 0, err
		}
		if !info.IsDir() {
			continue
		}
		shared := false
		for _, earlier := range seen {
			if os.SameFile(earlier, info) {
				shared = true
				break
			}
		}
		if shared {
			continue
		}
		seen = append(seen, info)
		entries, err := os.ReadDir(path)
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			skillPath := filepath.Join(path, entry.Name())
			skillInfo, err := os.Stat(skillPath)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return 0, err
			}
			if !skillInfo.IsDir() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(skillPath, "SKILL.md"))
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return 0, err
			}
			total += len(listingFrontmatter(data))
		}
	}
	return total, nil
}

func listingFrontmatter(data []byte) []byte {
	text := string(data)
	const open = "---\n"
	if !strings.HasPrefix(text, open) {
		return nil
	}
	rest := text[len(open):]
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return nil
	}
	return []byte(text[:len(open)+idx+len("\n---")])
}

func TestDiscoveryListingCountsSharedTreeOnce(t *testing.T) {
	dir := t.TempDir()
	tree := filepath.Join(dir, "tree")
	body := "---\nname: check\ndescription: \"one\"\n---\n\nbody\n"
	if err := os.MkdirAll(filepath.Join(tree, "check"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "check", "SKILL.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".claude/skills", ".agents/skills", ".codex/skills"} {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(tree, path); err != nil {
			t.Fatal(err)
		}
	}
	got, err := countDiscoveryListings(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := len(listingFrontmatter([]byte(body)))
	if got != want {
		t.Fatalf("discovery listings = %d, want %d", got, want)
	}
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

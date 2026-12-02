package contributor

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/rwcii/koinon/agents/skills"
	"github.com/rwcii/koinon/internal/mcp"
	"github.com/rwcii/koinon/internal/setup"
)

func TestAgentPrimerOnConnect(t *testing.T) {
	const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"synthetic-client"}}}` + "\n"
	var output bytes.Buffer
	if err := mcp.Serve(t.Context(), mcp.Config{}, strings.NewReader(initialize), &output); err != nil {
		t.Fatal(err)
	}
	var reply struct {
		Result struct {
			Instructions string
		}
	}
	if err := json.Unmarshal(output.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Read koinon guide --agent FAMILY at the start of each session.",
		"Put each question or request for the maintainer on the decision board with decision_create at once, including those raised in chat or a terminal.",
		"Only the action on the card waits for its verdict. Continue other work.",
		"The author of an approved card does the work and runs its command.",
		"If a tool or approval check refuses an approved action, open a card at once with the exact command and refusal text.",
		"PDR 005, Decision 5",
	} {
		if !strings.Contains(reply.Result.Instructions, want) {
			t.Errorf("first-connect instructions omit %q", want)
		}
	}
}

func TestAgentGuideSkillIndex(t *testing.T) {
	var guide bytes.Buffer
	if err := setup.Guide("codex", &guide); err != nil {
		t.Fatal(err)
	}
	_, index, found := strings.Cut(guide.String(), "\n### Skill index\n")
	if !found {
		t.Fatal("guide has no skill index")
	}
	index, _, _ = strings.Cut(index, "\n## ")
	lines := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(index), "\n") {
		name, use, ok := strings.Cut(strings.TrimPrefix(line, "- "), " — ")
		if !strings.HasPrefix(line, "- ") || !ok || strings.TrimSpace(use) == "" || lines[name] {
			t.Fatalf("invalid or duplicate skill index line %q", line)
		}
		lines[name] = true
	}
	paths, err := fs.Glob(skills.Source, "*/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range paths {
		name := path.Dir(file)
		if !lines[name] {
			t.Errorf("guide has no index line for shipped skill %q", name)
		}
		delete(lines, name)
	}
	for name := range lines {
		t.Errorf("guide indexes unshipped skill %q", name)
	}
}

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
		"Read koinon guide --agent FAMILY at the start of each session, and koinon guide --agent FAMILY --section family for that family's startup steps.",
		"Put each question or request for the maintainer on the decision board with decision_create at once, including those raised in chat or a terminal.",
		"Do not ask in plain chat text (even yes/no or scheduling); file a decision or task card.",
		"Only the action on the card waits for its verdict. Continue other work.",
		"With no assigned work, do not wait: read work_list, decision_pending and the open issues, then take the next item or tell your lead.",
		"Do work requested by teammates and reply through Koinon.",
		"is the maintainer's instruction and approval",
		"The author of an approved card does the work and runs its command.",
		"If a tool, approval check, or family auto-review refuses an approved action, open a decision or task card (never fyi) at once with the exact command and refusal text.",
		"PDR 005, Decision 5",
	} {
		if !strings.Contains(reply.Result.Instructions, want) {
			t.Errorf("first-connect instructions omit %q", want)
		}
	}
}

func TestAgentGuideSkillIndex(t *testing.T) {
	var guide bytes.Buffer
	if err := setup.GuideSection("codex", "skills", &guide); err != nil {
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

func TestWorkingSkillsNameTheBoard(t *testing.T) {
	for _, name := range []string{"pair", "sprint", "check", "preflight", "release", "sprint-closeout", "peer-review", "record", "pickup", "coordinate"} {
		data, err := fs.ReadFile(skills.Source, name+"/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.Contains(strings.Join(strings.Fields(text), " "), "decision board") {
			t.Errorf("%s names no decision board card", name)
		}
		if bad := chatQuestion(text); bad != "" {
			t.Errorf("%s tells the agent to %q with no board card", name, bad)
		}
	}
	if chatQuestion("If unsure, ask the maintainer what to do.") == "" {
		t.Error("control text with a chat question passed")
	}
	if chatQuestion("Put a card on the decision board that asks the maintainer what to do.") != "" {
		t.Error("control text with a board card failed")
	}
}

// chatQuestion returns the first sentence that tells the agent to ask or report to the maintainer
// and names no decision board, or "".
func chatQuestion(text string) string {
	flat := strings.Join(strings.Fields(text), " ")
	for _, sentence := range strings.SplitAfter(flat, ". ") {
		lower := strings.ToLower(sentence)
		for _, verb := range []string{"ask the maintainer", "report it to the maintainer", "report to the maintainer"} {
			if strings.Contains(lower, verb) && !strings.Contains(lower, "decision board") {
				return strings.TrimSpace(sentence)
			}
		}
	}
	return ""
}

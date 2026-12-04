package contributor

import (
	"strings"
	"testing"

	"github.com/rwcii/koinon/internal/setup"
)

// #836: a review, recheck, observer or repair checkout is removed in the same step that
// records the report. The checkout lives under one fixed directory. Removal uses the managed
// command, which runs git worktree remove on that exact path with no --force and no rm.
// Ignored content that must be kept, a submodule refusal, or a checkout a process is using
// stays, and the report names it. Ship and sprint closeout prune the item's trees after the
// merge and report how many linked worktrees remain. Coordinate counts them for each
// repository that has a team. Install and setup offer the cleanup commands.
func TestReviewWorktreeCleanup(t *testing.T) {
	const removal = "koinon review-worktree remove"
	const deleteBranch = "koinon review-worktree delete-branch"
	creators := []string{
		"agents/skills/peer-review/SKILL.md",
		"agents/skills/source-review/SKILL.md",
		"agents/skills/standards-review/SKILL.md",
		"agents/skills/pair/SKILL.md",
		"agents/skills/provenance/SKILL.md",
	}
	for _, name := range creators {
		text := read(t, name)
		for _, phrase := range []string{
			"koinon review-worktree add",
			"koinon review-worktree clean",
			removal,
			"~/.cache/koinon/review-worktrees",
			"git status --ignored --short",
			"working trees containing submodules cannot be moved or removed",
			"no `--force`",
		} {
			if !strings.Contains(text, phrase) {
				t.Errorf("%s lacks %q", name, phrase)
			}
		}
	}
	for _, name := range []string{"agents/skills/ship/SKILL.md", "agents/skills/sprint-closeout/SKILL.md"} {
		text := read(t, name)
		for _, phrase := range []string{removal, deleteBranch, "git worktree prune", "git worktree list", "linked worktrees"} {
			if !strings.Contains(text, phrase) {
				t.Errorf("%s lacks %q", name, phrase)
			}
		}
		if strings.Contains(text, "git branch -D") {
			t.Errorf("%s tells the agent to force-delete a branch", name)
		}
	}
	coordinate := read(t, "agents/skills/coordinate/SKILL.md")
	if !strings.Contains(coordinate, "git worktree list") || !strings.Contains(coordinate, "linked worktrees") {
		t.Error("coordinate does not count linked worktrees")
	}
	usage := read(t, "docs/USAGE.md")
	if strings.Contains(usage, `$TMPDIR/review-HASH`) {
		t.Error("USAGE still tells the observer to add a worktree under $TMPDIR")
	}
	for _, phrase := range []string{removal, "git status --ignored --short", "working trees containing submodules cannot be moved or removed"} {
		if !strings.Contains(usage, phrase) {
			t.Errorf("USAGE lacks %q", phrase)
		}
	}
	for family := range map[string]bool{"claude": true, "codex": true, "agy": true, "opencode": true, "grok": true, "deepseek": true} {
		var guide strings.Builder
		if err := setup.Guide(family, &guide); err != nil {
			t.Fatal(err)
		}
		text := guide.String()
		for _, phrase := range []string{
			"### Review checkouts",
			removal,
			deleteBranch,
			"~/.cache/koinon/review-worktrees",
			"git status --ignored --short",
			"git worktree prune",
			"git worktree list",
			"no --force",
			"working trees containing submodules cannot be moved or removed",
		} {
			if !strings.Contains(text, phrase) {
				t.Errorf("%s guide lacks %q", family, phrase)
			}
		}
	}
	for _, rule := range []string{
		"Bash(koinon review-worktree)",
		"Bash(koinon review-worktree *)",
		"Bash(git worktree prune)",
		"Bash(git worktree list)",
	} {
		if !containsRule(setup.ClaudePermissions, rule) {
			t.Errorf("Claude offer lacks %s", rule)
		}
	}
	if containsRule(setup.ClaudePermissions, "Bash(git branch -d *)") {
		t.Error("Claude offer auto-allows git branch -d")
	}
	if strings.Contains(strings.Join(setup.ClaudePermissions, "\n"), "rm -rf") {
		t.Error("Claude offer must not include raw rm -rf")
	}
	joined := strings.Join(setup.AgyPermissions, "\n")
	for _, phrase := range []string{
		`koinon\x20review-worktree\x20clean`,
		`koinon\x20review-worktree\x20remove`,
		`koinon\x20review-worktree\x20delete-branch`,
		"command(git worktree prune)",
		"command(git worktree list)",
	} {
		if !strings.Contains(joined, phrase) {
			t.Errorf("Antigravity offer lacks %s", phrase)
		}
	}
	if strings.Contains(joined, "git branch") {
		t.Error("Antigravity offer auto-allows git branch")
	}
	if strings.Contains(joined, "rm\\x20-rf") {
		t.Error("Antigravity offer must not include raw rm -rf")
	}
	openCode := strings.Join(setup.OpenCodePermissions, "\n")
	for _, phrase := range []string{"koinon review-worktree", "git worktree prune", "git worktree list"} {
		if !strings.Contains(openCode, phrase) {
			t.Errorf("OpenCode offer lacks %s", phrase)
		}
	}
	if strings.Contains(openCode, "git branch -d") {
		t.Error("OpenCode offer auto-allows git branch -d")
	}
	if strings.Contains(openCode, "rm -rf") {
		t.Error("OpenCode offer must not include raw rm -rf")
	}
	perms := read(t, "docs/PERMISSIONS.md")
	for _, phrase := range []string{"koinon review-worktree clean", removal, deleteBranch, "git worktree prune", "git worktree list", "~/.cache/koinon/review-worktrees"} {
		if !strings.Contains(perms, phrase) {
			t.Errorf("PERMISSIONS.md lacks %q", phrase)
		}
	}
	record := read(t, "docs/product/pdr/003-runtime-installation-and-recovery.md")
	if !strings.Contains(record, "#836") || !strings.Contains(record, "~/.cache/koinon/review-worktrees") {
		t.Error("PDR 003 does not record the #836 review-checkout decision")
	}
	wdr := read(t, "docs/engineering/wdr/003-pairing-and-independent-review.md")
	if !strings.Contains(wdr, "koinon review-worktree add") || strings.Contains(wdr, `$TMPDIR`) {
		t.Error("WDR 003 still sends the observer's scratch copy to $TMPDIR")
	}
}

func containsRule(rules []string, rule string) bool {
	for _, got := range rules {
		if got == rule {
			return true
		}
	}
	return false
}

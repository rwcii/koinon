package library

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	skills "github.com/rwcii/koinon/agents/skills"
	reference "github.com/rwcii/koinon/docs"
	"github.com/rwcii/koinon/internal/capabilities"
	"github.com/rwcii/koinon/internal/skillmeta"
)

func sources(t *testing.T) (fstest.MapFS, fstest.MapFS) {
	t.Helper()
	result := fstest.MapFS{}
	err := fs.WalkDir(skills.Source, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() {
			b, err := fs.ReadFile(skills.Source, p)
			if err != nil {
				return err
			}
			result[p] = &fstest.MapFile{Data: b}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(reference.Permissions, "PERMISSIONS.md")
	if err != nil {
		t.Fatal(err)
	}
	return result, fstest.MapFS{"PERMISSIONS.md": {Data: b}}
}
func synthetic(name string) []byte {
	return []byte("---\nname: " + name + "\ndescription: synthetic skill\n---\n\n# Fixture\n\n<!-- koinon:repository-facts -->\n```json\n{\"version\":1,\"filename\":\".koinon/skills/" + name + ".md\",\"fields\":[]}\n```\n")
}
func TestEmbeddedExactSourceAndDescriptors(t *testing.T) {
	catalog, err := Embedded("dev")
	if err != nil {
		t.Fatal(err)
	}
	canonicalPaths, _ := fs.Glob(skills.Source, "*/SKILL.md")
	if len(canonicalPaths) < 13 || len(catalog.Items) != len(canonicalPaths)+8 || len(catalog.Digest) != 64 {
		t.Fatalf("incomplete catalog: %d/%s", len(catalog.Items), catalog.Digest)
	}
	seen := map[string]bool{}
	var commands []Command
	for _, item := range catalog.Items {
		if seen[item.ID] || item.RequiringRelease != "development" || item.ContentDigest != digest([]byte(item.Content)) {
			t.Fatalf("invalid metadata: %s", item.ID)
		}
		seen[item.ID] = true
		if item.Kind == "skill" {
			b, err := fs.ReadFile(skills.Source, item.Name+"/SKILL.md")
			if err != nil || !bytes.Equal(b, []byte(item.Content)) {
				t.Fatalf("source differs: %s", item.ID)
			}
			if len(item.Destinations) != 2*len(capabilities.Families())+3 {
				t.Fatalf("family coverage: %s", item.ID)
			}
			for _, target := range item.Destinations {
				if !strings.HasSuffix(target.Path, item.Name+"/SKILL.md") && target.Path != "" {
					t.Fatal(target)
				}
				if target.Scope == "machine" && target.Family != "codex" && target.Discovery == "verified" {
					t.Fatal("invented native proof")
				}
			}
			if item.Name == "handoff" || item.Name == "pickup" {
				if len(item.FeatureRequirements) != 0 {
					t.Fatal("advertised unimplemented context management")
				}
			}
		}
		if item.ID == "setup.opencode-commands" {
			var payload struct{ Commands []Command }
			if err := json.Unmarshal([]byte(item.Content), &payload); err != nil {
				t.Fatal(err)
			}
			commands = payload.Commands
		}
		if item.ID == "setup.permissions" {
			b, _ := fs.ReadFile(reference.Permissions, "PERMISSIONS.md")
			if !bytes.Equal(b, []byte(item.Content)) {
				t.Fatal("copied permissions source")
			}
		}
		// The runner ships with the bytes of scripts/preflight-run.sh, at a project path (#814).
		if item.ID == "setup.preflight-runner" {
			b, err := os.ReadFile(filepath.Join("..", "..", "scripts", "preflight-run.sh"))
			if err != nil || !bytes.Equal(b, []byte(item.Content)) || len(item.Destinations) == 0 {
				t.Fatalf("preflight runner item: %v", err)
			}
			for _, d := range item.Destinations {
				if d.Scope != "project" || d.Path != "scripts/koinon-preflight-run.sh" {
					t.Fatalf("preflight runner destination %+v", d)
				}
			}
			targets, err := catalog.Targets(item.Destinations[0].Family, "project", item.ID)
			if err != nil || len(targets) != 1 || targets[0].Path != "scripts/koinon-preflight-run.sh" || !bytes.Equal(targets[0].Expected, b) {
				t.Fatalf("preflight runner targets %v %v", targets, err)
			}
		}
	}
	if len(commands) != len(canonicalPaths) {
		t.Fatal("incomplete wrappers")
	}
	for _, command := range commands {
		name := strings.TrimSuffix(strings.TrimPrefix(command.Path, ".opencode/commands/"), ".md")
		b, _ := fs.ReadFile(skills.Source, name+"/SKILL.md")
		_, desc, err := skillmeta.Metadata(b, name)
		if err != nil || command.Content != string(skillmeta.CommandWrapper(name, desc)) {
			t.Fatal("wrapper differs")
		}
	}
	again, err := Embedded("dev")
	if err != nil || catalog.Digest != again.Digest {
		t.Fatal("nondeterministic catalog")
	}
	release, err := Embedded("v1.2.3")
	if err != nil || release.Digest == catalog.Digest {
		t.Fatal("release metadata not fingerprinted")
	}
}
func TestPairQualityReporterTarget(t *testing.T) {
	catalog, err := Embedded("dev")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("..", "..", "scripts", "pair-quality.sh"))
	if err != nil {
		t.Fatal(err)
	}
	const itemID = "setup.pair-quality-reporter"
	const destination = "scripts/koinon-pair-quality.sh"
	item, err := catalog.Read("codex", itemID)
	if err != nil {
		t.Fatal(err)
	}
	if item.Item.Kind != "setup" || len(item.Item.Destinations) == 0 {
		t.Fatalf("unexpected reporter item: %s, destinations %v", item.Item.Kind, item.Item.Destinations)
	}
	for _, d := range item.Item.Destinations {
		if d.Scope != "project" || d.Path != destination {
			t.Fatalf("reporter destination: %+v", d)
		}
		targets, err := catalog.Targets(d.Family, d.Scope, itemID)
		if err != nil || len(targets) != 1 || targets[0].Path != destination ||
			targets[0].Kind != "file" || !bytes.Equal(targets[0].Expected, want) {
			t.Fatalf("invalid reporter target for %s: %v", d.Family, err)
		}
	}
}

func TestSourceCompletenessBoundsAndPrivacy(t *testing.T) {
	source, perms := sources(t)
	baseline, err := Build(source, perms, "dev")
	if err != nil {
		t.Fatal(err)
	}
	source["new-example/SKILL.md"] = &fstest.MapFile{Data: synthetic("new-example")}
	// Files outside the embedding whitelist cannot be promoted into the catalog.
	source["ROOT-POLICY.md"] = &fstest.MapFile{Data: []byte("private-fixture-root-authority")}
	source["new-example/notes.md"] = &fstest.MapFile{Data: []byte("private-fixture-notes")}
	updated, err := Build(source, perms, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Items) != len(baseline.Items)+1 || updated.Digest == baseline.Digest {
		t.Fatal("new skill omitted from catalog/fingerprint")
	}
	bytes, _ := json.Marshal(updated)
	if strings.Contains(string(bytes), "private-fixture-") {
		t.Fatal("noncanonical source leaked")
	}
	source["new-example/SKILL.md"].Data = []byte("malformed")
	if _, err := Build(source, perms, "dev"); err == nil {
		t.Fatal("invalid future skill silently omitted")
	}
	source["new-example/SKILL.md"].Data = append(synthetic("new-example"), make([]byte, MaxItemBytes)...)
	if _, err := Build(source, perms, "dev"); err == nil {
		t.Fatal("oversized item accepted")
	}
	source, perms = sources(t)
	for i := 0; i < 20; i++ {
		name := string(rune('a'+i)) + "-fixture"
		source[name+"/SKILL.md"] = &fstest.MapFile{Data: synthetic(name)}
	}
	if _, err := Build(source, perms, "dev"); err == nil {
		t.Fatal("item bound ignored")
	}
}
func TestSchemaAndFactValues(t *testing.T) {
	b, _ := fs.ReadFile(skills.Source, "check/SKILL.md")
	schema, err := ParseFacts(b, "check")
	if err != nil {
		t.Fatal(err)
	}
	prefix := "# Facts\n## Version\n1\n## Skill\ncheck\n## Sources\n- AGENTS.md\n"
	good := prefix + "## Base branch\norigin/example\n## Required checks\nfixture-check\n"
	values, err := ParseFactValues([]byte(good), "check", schema)
	if err != nil || values.Fields["Conditional checks"] != "none" || values.Fields["Built artifact checks"] != "none" {
		t.Fatalf("defaults: %v %v", values, err)
	}
	const artifact = "- Binary: fixture; build target: fixture-bin; command: ./out/fixture --version"
	values, err = ParseFactValues([]byte(good+"## Built artifact checks\n"+artifact+"\n"), "check", schema)
	if err != nil || values.Fields["Built artifact checks"] != artifact {
		t.Fatalf("artifact checks: %v %v", values, err)
	}
	for _, bad := range []string{prefix, good + "## Unknown\nx\n", good + "## Base branch\nother\n", strings.Replace(good, "AGENTS.md", "../private.md", 1), strings.Replace(good, "fixture-check", "bad\rvalue", 1), strings.Replace(good, "check\n## Sources", "wrong\n## Sources", 1)} {
		if _, err := ParseFactValues([]byte(bad), "check", schema); err == nil {
			t.Fatalf("invalid facts accepted: %s", bad)
		}
	}
	for _, text := range []string{
		strings.ReplaceAll(good, "\n", "\r\n"),
		strings.Replace(good, "- AGENTS.md\n", "- AGENTS.md\n\n- README.md\n", 1),
		strings.Replace(good, "fixture-check", "Print the literal ${VALUE} and $(command) examples.", 1),
	} {
		parsed, err := ParseFactValues([]byte(text), "check", schema)
		if err != nil || len(parsed.Sources) == 0 || parsed.Fields["Required checks"] == "" {
			t.Fatalf("inert fact text rejected: %v", err)
		}
		if strings.Contains(text, "${VALUE}") && parsed.Fields["Required checks"] != "Print the literal ${VALUE} and $(command) examples." {
			t.Fatalf("literal text changed: %q", parsed.Fields["Required checks"])
		}
	}
	for _, bad := range [][]byte{bytes.Replace(b, []byte("\"required\": true"), []byte("\"required\": true, \"default\": \"invented\""), 1), bytes.Replace(b, []byte("\"version\": 1"), []byte("\"version\": 2"), 1), append(b, []byte("extra")...)} {
		if _, err := ParseFacts(bad, "check"); err == nil {
			t.Fatal("invalid schema accepted")
		}
	}
}

// The guide's team steps take project data from declared fact fields (#453): the spin-up
// facts give the start directory and roles, and the handoff facts give the handoff path. A
// repository without a sidecar uses the defaults; one with a sidecar is present-valid and
// gives its own values.
func TestTeamSkillFactBindings(t *testing.T) {
	c, err := Embedded("test")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		skill  string
		fields map[string]string
	}{
		{"spin-up", map[string]string{"Start directory": "worktrees/team", "Roles": "review"}},
		{"handoff", map[string]string{"Handoff path": ".snapshots/<agent>/ in main checkout"}},
	} {
		read, err := c.Read("codex", "skill."+test.skill)
		if err != nil {
			t.Fatal(err)
		}
		defaults := map[string]string{}
		for _, field := range read.Item.Facts.Fields {
			if field.Default != nil {
				defaults[field.Heading] = *field.Default
			}
		}
		for heading := range test.fields {
			if defaults[heading] == "" {
				t.Fatalf("%s declares no default for %q: %+v", test.skill, heading, read.Item.Facts.Fields)
			}
		}
		root := t.TempDir()
		ctx := InspectionContext{Family: "codex", Scope: "project", ProjectRoot: root, Repository: "/synthetic/common"}
		if state := (Inspector{}).InspectItem(c, ctx, "skill."+test.skill, nil).Facts; state == nil || state.State != "no-sidecar-needed" {
			t.Fatalf("%s without a sidecar: %+v", test.skill, state)
		}
		text := "# Synthetic facts\n\n## Version\n1\n## Skill\n" + test.skill + "\n## Sources\n- README.md\n"
		for heading, value := range test.fields {
			text += "## " + heading + "\n" + value + "\n"
		}
		values, err := ParseFactValues([]byte(text), test.skill, read.Item.Facts)
		if err != nil {
			t.Fatal(test.skill, err)
		}
		for heading, value := range test.fields {
			if values.Fields[heading] != value {
				t.Fatalf("%s %q: %q", test.skill, heading, values.Fields[heading])
			}
		}
		file := filepath.Join(root, read.Item.Facts.Filename)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if state := (Inspector{}).InspectItem(c, ctx, "skill."+test.skill, nil).Facts; state == nil || state.State != "present-valid" {
			t.Fatalf("%s with a sidecar: %+v", test.skill, state)
		}
	}
}

// A standard lens brief is the text under its "### NAME" heading in the "## Standard lenses"
// section of the preflight skill, and nothing else (#814).
func TestStandardLens(t *testing.T) {
	source := fstest.MapFS{"preflight/SKILL.md": {Data: []byte("# Preflight\n\n### wording\n\nNot standard.\n\n" +
		"## Standard lenses\n\nIntro.\n\n### other\n\nOther brief.\n\n### wording\n\nThe wording brief.\nSecond line.\n\n" +
		"## Repository facts\n\n### wording\n\nNot standard either.\n")}}
	got, err := StandardLens(source, "wording")
	if err != nil || got != "The wording brief.\nSecond line.\n" {
		t.Fatalf("%q %v", got, err)
	}
	for _, name := range []string{"missing", "Wording", "../wording", "", "intro"} {
		if _, err := StandardLens(source, name); err != ErrNoStandardLens {
			t.Errorf("%q: %v", name, err)
		}
	}
	embedded, err := EmbeddedStandardLens("wording")
	if err != nil || !strings.Contains(embedded, "alarming or pejorative") {
		t.Fatalf("embedded wording lens: %q %v", embedded, err)
	}
}

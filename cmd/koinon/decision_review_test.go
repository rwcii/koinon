package main

import (
	"flag"
	"io"
	"testing"
)

func TestDecisionReviewFlagsStayInReview(t *testing.T) {
	flags := flag.NewFlagSet("decision edit", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	changes := flags.String("changes", "", "changes")
	by := flags.String("review-by", "", "review by")
	result := flags.String("review-result", "", "review result")
	revision := flags.Int64("review-revision", 0, "review revision")
	if err := flags.Parse([]string{"--changes", "none", "--review-by", "codex-koinon", "--review-revision", "2", "--review-result", "The facts match the code."}); err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
	body := map[string]any{}
	appendDecisionFields(body, set, map[string]*string{"changes": changes, "review-by": by, "review-result": result}, map[string]*int64{"review-revision": revision})
	if _, present := body["review_by"]; present {
		t.Fatalf("review flag copied to the top level: %v", body)
	}
	if body["changes"] != "none" {
		t.Fatalf("changes: %v", body["changes"])
	}
	review, _ := body["review"].(map[string]any)
	if review["by"] != "codex-koinon" || review["revision"] != int64(2) || review["result"] != "The facts match the code." {
		t.Fatalf("review: %v", body["review"])
	}
	flags = flag.NewFlagSet("decision edit", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	by = flags.String("review-by", "", "")
	result = flags.String("review-result", "", "")
	revision = flags.Int64("review-revision", 0, "")
	if err := flags.Parse([]string{"--review-by", "codex-koinon", "--review-revision", "2", "--review-result", "The facts match the code."}); err != nil {
		t.Fatal(err)
	}
	set = map[string]bool{}
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
	body = map[string]any{}
	appendDecisionFields(body, set, map[string]*string{"review-by": by, "review-result": result}, map[string]*int64{"review-revision": revision})
	if len(body) != 1 {
		t.Fatalf("review-only body: %v", body)
	}
}

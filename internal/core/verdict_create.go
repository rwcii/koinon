package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

func (target verdictTarget) creation() bool {
	return target.base != "" && target.ref != "" && target.pr == 0 && target.sha != ""
}

func (target verdictTarget) createCommand(argv []string) bool {
	prefix := []string{"gh", "api", "--hostname", "github.com", "--method", "POST",
		"repos/" + target.repo + "/pulls", "-f", "head=" + strings.TrimPrefix(target.ref, "refs/heads/"),
		"-f", "base=" + target.base, "-f"}
	if len(argv) != len(prefix)+3 || !slices.Equal(argv[:len(prefix)], prefix) {
		return false
	}
	title, ok := strings.CutPrefix(argv[len(prefix)], "title=")
	return ok && strings.TrimSpace(title) != "" && argv[len(prefix)+1] == "-f" &&
		strings.HasPrefix(argv[len(prefix)+2], "body=")
}

type verdictPRBranch struct {
	Ref, SHA string
	Repo     struct {
		FullName string `json:"full_name"`
	}
}

type verdictPullRequest struct {
	Number     int64
	State, URL string
	Head, Base verdictPRBranch
}

func (pr verdictPullRequest) identifies(target verdictTarget) bool {
	return pr.Number > 0 && strings.EqualFold(pr.URL, "https://api.github.com/"+target.prAPI())
}

func (target verdictTarget) createResult(ctx context.Context, run verdictCommandRunner, dir string, env []string, data []byte, err error) (int64, string, string) {
	if reason := verdictGitHubRefusal(err); reason != "" {
		return 0, "refused", reason
	}
	var created verdictPullRequest
	if err != nil || json.Unmarshal(data, &created) != nil {
		return 0, "unknown", "github_pr_creation_unconfirmed"
	}
	target.pr = created.Number
	if !created.identifies(target) {
		return 0, "unknown", "github_pr_creation_unconfirmed"
	}
	if created.State == "open" && created.Head.SHA == target.sha &&
		target.ref == "refs/heads/"+created.Head.Ref && target.base == created.Base.Ref &&
		strings.EqualFold(created.Head.Repo.FullName, target.repo) &&
		strings.EqualFold(created.Base.Repo.FullName, target.repo) {
		return created.Number, "completed", fmt.Sprintf("github_pr_%d_created", created.Number)
	}

	// A canceled caller must not cut off cleanup of an identified PR from this POST.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), verdictPRCloseTimeout)
	defer cancel()
	data, err = run(cleanup, dir, env, "gh", "api", "--hostname", "github.com", "--method", "PATCH",
		target.prAPI(), "-f", "state=closed")
	var closed verdictPullRequest
	if err == nil && json.Unmarshal(data, &closed) == nil && closed.Number == target.pr &&
		closed.identifies(target) && closed.State == "closed" {
		return created.Number, "refused", fmt.Sprintf("github_pr_%d_mismatch_closed", created.Number)
	}
	return created.Number, "unknown", fmt.Sprintf("github_pr_%d_mismatch_close_unconfirmed", created.Number)
}

func verdictCreateError(pr int64, result, reason string) error {
	switch {
	case result == "refused" && pr != 0:
		return workError("verdict_pr_mismatch_closed", fmt.Sprintf("GitHub pull request #%d did not match the approved target and was closed", pr))
	case result == "refused":
		return workError("verdict_remote_refused", "GitHub refused the approved pull request creation ("+reason+")")
	case pr != 0:
		return workError("verdict_run_unconfirmed", fmt.Sprintf("GitHub pull request #%d did not match the approved target and closure could not be confirmed; check it before retrying", pr))
	default:
		return workError("verdict_run_unconfirmed", "GitHub did not confirm which pull request was created; check the approved repository before retrying")
	}
}

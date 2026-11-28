package platform

import (
	"context"
	"os/exec"
	"strings"
)

// gitShim is the PATH Git of a launchd job, whose PATH is /usr/bin:/bin:/usr/sbin:/sbin.
var gitShim = "/usr/bin/git"

// developerGit asks xcrun once for the Git of the selected developer tools.
var developerGit = func(ctx context.Context) (string, error) {
	data, err := exec.CommandContext(ctx, "/usr/bin/xcrun", "--find", "git").Output()
	return strings.TrimSpace(string(data)), err
}

package platform

import "context"

// gitShim is the PATH Git of a launchd job, whose PATH is /usr/bin:/bin:/usr/sbin:/sbin.
var gitShim = "/usr/bin/git"

// developerGit asks xcrun once for the Git of the selected developer tools.
var developerGit = func(ctx context.Context) (string, error) {
	return findOutput(ctx, "/usr/bin/xcrun", "--find", "git")
}

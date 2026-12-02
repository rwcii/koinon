package platform

import "context"

// gitShim is empty: Linux has no Git shim, so the daemon runs Git from PATH.
var gitShim = ""

var developerGit = func(context.Context) (string, error) { return "", nil }

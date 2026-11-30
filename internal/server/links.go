package server

import (
	"context"

	"github.com/abjelosevic88/pocket-homelab-core/sdk/appkit"
)

// Pocket Core app links (docs/links.md in pocket-homelab-core), Insights as
// the target: Insights offers nothing to other apps yet (no outputs before
// the views are checked by hand), so a link token may only ask who it is.
var linkRoutes = appkit.Routes{
	appkit.R("GET", `^/api/v1/auth/me$`, ""),
}

// linkAllows reports whether a link token with these scopes may make a request.
var linkAllows = linkRoutes.Allow()

const linkAppKey ctxKey = 2

// linkApp is the acting app's slug when the request came in on a link token.
func linkApp(ctx context.Context) string {
	a, _ := ctx.Value(linkAppKey).(string)
	return a
}

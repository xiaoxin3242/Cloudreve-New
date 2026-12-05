package mcp

import (
	"fmt"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
)

// Principal is the user an MCP session is allowed to act as.
//
// Scoped is false for first-party access tokens, which are not limited to OAuth
// scopes. Scoped is true for agent tokens and OAuth access tokens, which must
// carry each required scope. Roots limits the session to those folders; empty
// means anywhere.
type Principal struct {
	User   *ent.User
	Scopes []string
	Scoped bool
	Roots  []*fs.URI
	// DenyAll forces every path check to fail. It is set when a token carries a
	// folder restriction that cannot be parsed: an empty Roots means "anywhere",
	// so falling back to it would widen a restricted token to the whole drive.
	// A dedicated flag is used instead of a sentinel URI because a sentinel is
	// itself a real path, and its own children would still pass the check.
	DenyAll bool
}

// group returns the user's group. Unlike the upstream fork this build has a
// single group per user (no membership unions), so reading the edge directly is
// equivalent to that fork's EffectiveGroup for our purposes.
func (p Principal) group() *ent.Group {
	if p.User == nil {
		return nil
	}
	return p.User.Edges.Group
}

// permissionEnabled reports whether the user's group has the given bit set.
func (p Principal) permissionEnabled(flag int) bool {
	g := p.group()
	if g == nil || g.Permissions == nil {
		return false
	}
	return g.Permissions.Enabled(flag)
}

// allow enforces OAuth/agent scopes. Write implies Read for the same resource:
// a token allowed to modify files can obviously read them, and requiring both
// bits would surprise anyone hand-editing a client config.
func (p Principal) allow(required ...string) error {
	if !p.Scoped {
		return nil
	}
	granted := make(map[string]struct{}, len(p.Scopes)*2)
	for _, scope := range p.Scopes {
		granted[scope] = struct{}{}
		if resource, ok := strings.CutSuffix(scope, ".Write"); ok && resource != "" {
			granted[resource+".Read"] = struct{}{}
		}
	}
	for _, scope := range required {
		if _, ok := granted[scope]; !ok {
			return fmt.Errorf("insufficient scope: %s", scope)
		}
	}
	return nil
}

// allowURI requires every URI to be equal to or under one of the Roots.
func (p Principal) allowURI(uid string, uris ...*fs.URI) error {
	if p.DenyAll {
		return fmt.Errorf("token scope is invalid and denies all paths")
	}
	if len(p.Roots) == 0 {
		return nil
	}
	for _, u := range uris {
		allowed := false
		for _, root := range p.Roots {
			if u.EqualOrIsDescendantOf(root, uid) {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("outside token scope: %s", u.String())
		}
	}
	return nil
}

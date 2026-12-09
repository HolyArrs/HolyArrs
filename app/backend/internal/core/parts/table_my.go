package parts

// My account's outside sign-ins: each person's own Trakt sign-in. They are
// part of the core app, like the owner's Trakt sign-in in Settings.
func init() {
	for _, r := range []string{
		"GET /api/v1/my/trakt", "PUT /api/v1/my/trakt", "POST /api/v1/my/trakt", "POST /api/v1/my/trakt/check", "DELETE /api/v1/my/trakt",
	} {
		routeOwners[r] = Core
	}
}

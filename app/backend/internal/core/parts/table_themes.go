package parts

// Themes are part of the core app: every person's look and the server default.
func init() {
	for _, r := range []string{
		"GET /api/v1/my/theme", "PUT /api/v1/my/theme",
		"GET /api/v1/my/themes", "POST /api/v1/my/themes", "PUT /api/v1/my/themes/{id}", "DELETE /api/v1/my/themes/{id}",
		"GET /api/v1/settings/theme", "PUT /api/v1/settings/theme",
		"GET /api/v1/settings/theme/css", "PUT /api/v1/settings/theme/css", "GET /api/v1/public/custom.css",
	} {
		routeOwners[r] = Core
	}
}

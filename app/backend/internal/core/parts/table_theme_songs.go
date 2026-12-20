package parts

// Theme songs: the settings and Fill missing themes go with the media
// parts, a title's theme with its title.
func init() {
	routeOwners["GET /api/v1/settings/theme-songs"] = Media
	routeOwners["PUT /api/v1/settings/theme-songs"] = Media
	routeOwners["GET /api/v1/titles/{id}/theme-song"] = ByTitle
	routeOwners["POST /api/v1/titles/{id}/theme-song"] = ByTitle
	routeOwners["POST /api/v1/titles/{id}/theme-song/choose"] = ByTitle
	routeOwners["GET /api/v1/titles/{id}/theme-song/candidates/{candidate}/preview"] = ByTitle
	routeOwners["PUT /api/v1/titles/{id}/theme-song/file"] = ByTitle
	routeOwners["POST /api/v1/theme-songs/fill"] = Media
	jobOwners["find_theme_song"] = ByTitle
	jobOwners["save_theme_song"] = ByTitle
	jobOwners["fill_theme_songs"] = Media
	// Each writes into the Library folder.
	HandsOffKinds["find_theme_song"] = true
	HandsOffKinds["save_theme_song"] = true
	HandsOffKinds["fill_theme_songs"] = true
	HandsOffRoutes["POST /api/v1/titles/{id}/theme-song"] = true
	HandsOffRoutes["POST /api/v1/titles/{id}/theme-song/choose"] = true
	HandsOffRoutes["PUT /api/v1/titles/{id}/theme-song/file"] = true
	HandsOffRoutes["POST /api/v1/theme-songs/fill"] = true
}

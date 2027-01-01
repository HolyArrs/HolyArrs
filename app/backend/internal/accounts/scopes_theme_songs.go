package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// Theme songs: the settings for settings people, a title's theme and Fill
// missing themes for those who manage the Library.
func init() {
	RoutePerms["GET /api/v1/settings/theme-songs"] = webserver.PermSettings
	RoutePerms["PUT /api/v1/settings/theme-songs"] = webserver.PermSettings
	RoutePerms["GET /api/v1/titles/{id}/theme-song"] = webserver.PermManageLibrary
	RoutePerms["POST /api/v1/titles/{id}/theme-song"] = webserver.PermManageLibrary
	RoutePerms["POST /api/v1/titles/{id}/theme-song/choose"] = webserver.PermManageLibrary
	RoutePerms["GET /api/v1/titles/{id}/theme-song/candidates/{candidate}/preview"] = webserver.PermManageLibrary
	RoutePerms["PUT /api/v1/titles/{id}/theme-song/file"] = webserver.PermManageLibrary
	RoutePerms["POST /api/v1/theme-songs/fill"] = webserver.PermManageLibrary
	RouteScopes["GET /api/v1/settings/theme-songs"] = webserver.ScopeAdmin
	ReadRoutes["GET /api/v1/titles/{id}/theme-song"] = true
	ReadRoutes["GET /api/v1/titles/{id}/theme-song/candidates/{candidate}/preview"] = true
}

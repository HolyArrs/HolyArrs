package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// The email routes take a plugin token only; the handler refuses people.
func init() {
	RoutePerms["GET /api/v1/plugin-hooks/email"] = webserver.NeedOwner
	RouteScopes["GET /api/v1/plugin-hooks/email"] = webserver.ScopeAdmin
	RoutePerms["POST /api/v1/plugin-hooks/email"] = webserver.NeedOwner
	// Who gets those emails: the list shows people's own addresses.
	RoutePerms["GET /api/v1/plugin-readers"] = webserver.NeedOwner
	RouteScopes["GET /api/v1/plugin-readers"] = webserver.ScopeAdmin
	RoutePerms["PUT /api/v1/plugin-readers"] = webserver.NeedOwner
	RoutePerms["DELETE /api/v1/plugin-readers/{id}"] = webserver.NeedOwner
}

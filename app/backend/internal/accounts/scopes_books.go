package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

func init() {
	RoutePerms["GET /readarr/"] = webserver.PermManageLibrary
	RoutePerms["POST /readarr/"] = webserver.PermManageLibrary
	RoutePerms["PUT /readarr/"] = webserver.PermManageLibrary
	RoutePerms["DELETE /readarr/"] = webserver.PermManageLibrary
}

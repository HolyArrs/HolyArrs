package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

func init() {
	RoutePerms["POST /api/v1/outside-lists/discover/preview"] = webserver.PermSettings
	RoutePerms["GET /api/v1/outside-lists/discover/options"] = webserver.PermSettings
}

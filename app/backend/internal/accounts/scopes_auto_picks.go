package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

func init() {
	RoutePerms["GET /api/v1/explore/auto-picks"] = webserver.NeedSignedIn
	RoutePerms["PUT /api/v1/explore/auto-picks"] = webserver.NeedSignedIn
	RoutePerms["POST /api/v1/explore/auto-picks/run"] = webserver.NeedSignedIn
	ReadRoutes["GET /api/v1/explore/auto-picks"] = true
}

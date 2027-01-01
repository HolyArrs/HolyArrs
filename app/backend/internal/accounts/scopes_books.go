package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// Adding a book manages the Library, as adding a movie does.
func init() { RoutePerms["POST /api/v1/books"] = webserver.PermManageLibrary }

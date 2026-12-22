package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// Uploading a subtitle manages the Library, as choosing one does.
func init() { RoutePerms["POST /api/v1/files/{id}/subtitles/upload"] = webserver.PermManageLibrary }

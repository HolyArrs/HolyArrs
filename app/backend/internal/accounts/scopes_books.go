package accounts

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"

// Adding a book manages the Library, as adding a movie does. So does looking
// one up, which is there for adding, importing and matching. The pages of a
// book, an author and a series are for everyone who sees the Library.
func init() {
	RoutePerms["POST /api/v1/books"] = webserver.PermManageLibrary
	RoutePerms["GET /api/v1/books/lookup"] = webserver.PermManageLibrary
	RoutePerms["GET /api/v1/books/search"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/books/details/{id}"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/books/authors/{id}"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/books/series/{id}"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/books/details/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["PUT /api/v1/books/details/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["DELETE /api/v1/books/details/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/books/authors/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["PUT /api/v1/books/authors/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["DELETE /api/v1/books/authors/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/books/series/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["PUT /api/v1/books/series/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["DELETE /api/v1/books/series/{id}/follow"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/explore/books"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/titles/{id}/book"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/titles/{id}/book/shelves"] = webserver.NeedSignedIn
	RoutePerms["GET /api/v1/artwork/openlibrary/{kind}/{id}"] = webserver.NeedSignedIn
	RoutePerms["GET /readarr/"] = webserver.PermManageLibrary
	RoutePerms["POST /readarr/"] = webserver.PermManageLibrary
	RoutePerms["PUT /readarr/"] = webserver.PermManageLibrary
	RoutePerms["DELETE /readarr/"] = webserver.PermManageLibrary
}

package parts

// Books are a part of their own, behind a held-back switch.
func init() {
	routeOwners["POST /api/v1/books"] = Of(Books)
	routeOwners["GET /api/v1/books/lookup"] = Of(Books)
	routeOwners["GET /api/v1/books/search"] = Of(Books)
	routeOwners["GET /api/v1/books/details/{id}"] = Of(Books)
	routeOwners["GET /api/v1/books/authors/{id}"] = Of(Books)
	routeOwners["GET /api/v1/books/series/{id}"] = Of(Books)
	routeOwners["GET /api/v1/books/details/{id}/follow"] = Of(Books)
	routeOwners["PUT /api/v1/books/details/{id}/follow"] = Of(Books)
	routeOwners["DELETE /api/v1/books/details/{id}/follow"] = Of(Books)
	routeOwners["GET /api/v1/books/authors/{id}/follow"] = Of(Books)
	routeOwners["PUT /api/v1/books/authors/{id}/follow"] = Of(Books)
	routeOwners["DELETE /api/v1/books/authors/{id}/follow"] = Of(Books)
	routeOwners["GET /api/v1/books/series/{id}/follow"] = Of(Books)
	routeOwners["PUT /api/v1/books/series/{id}/follow"] = Of(Books)
	routeOwners["DELETE /api/v1/books/series/{id}/follow"] = Of(Books)
	routeOwners["GET /api/v1/explore/books"] = Of(Books)
	routeOwners["GET /api/v1/titles/{id}/book"] = Of(Books)
	routeOwners["GET /api/v1/titles/{id}/book/shelves"] = Of(Books)
	screenOwners["/library/authors/[id]"] = Of(Books)
	screenOwners["/library/bookseries/[id]"] = Of(Books)
	loopOwners["book_gates"] = Of(Books)
	jobOwners["refresh_books"] = Of(Books)
}

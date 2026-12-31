package parts

// Books are a part of their own, behind a held-back switch.
func init() {
	routeOwners["POST /api/v1/books"] = Of(Books)
	routeOwners["GET /api/v1/books/lookup"] = Of(Books)
	routeOwners["GET /api/v1/titles/{id}/book"] = Of(Books)
	routeOwners["GET /api/v1/titles/{id}/book/shelves"] = Of(Books)
	loopOwners["book_gates"] = Of(Books)
	jobOwners["refresh_books"] = Of(Books)
}

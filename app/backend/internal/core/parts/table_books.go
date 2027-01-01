package parts

// Books are a part of their own, behind a held-back switch.
func init() {
	routeOwners["POST /api/v1/books"] = Of(Books)
	routeOwners["GET /api/v1/books/lookup"] = Of(Books)
	loopOwners["book_gates"] = Of(Books)
	jobOwners["refresh_books"] = Of(Books)
}

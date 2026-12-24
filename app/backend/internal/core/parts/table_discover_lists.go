package parts

func init() {
	routeOwners["POST /api/v1/outside-lists/discover/preview"] = Media
	routeOwners["GET /api/v1/outside-lists/discover/options"] = Media
}

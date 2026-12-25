package parts

func init() {
	routeOwners["GET /api/v1/explore/auto-picks"] = Media
	routeOwners["PUT /api/v1/explore/auto-picks"] = Media
	routeOwners["POST /api/v1/explore/auto-picks/run"] = Media
}

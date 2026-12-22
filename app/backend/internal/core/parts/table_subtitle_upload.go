package parts

// Uploading a subtitle belongs to the Subtitles part.
func init() { routeOwners["POST /api/v1/files/{id}/subtitles/upload"] = subtitles }

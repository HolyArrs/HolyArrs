package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/http"
	"sync"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// openapiJSON describes every /api/v1 route. It is generated from the code
// (routes, permissions, scopes, parts) by TestOpenAPIGenerated, which also
// fails when the committed file and the code disagree.
//
//go:generate go test -run TestOpenAPIGenerated -update .
//go:embed openapi.json
var openapiJSON []byte

var (
	openapiNoBooksOnce sync.Once
	openapiNoBooksJSON []byte
)

func openapiWithoutBooks() []byte {
	openapiNoBooksOnce.Do(func() {
		var doc map[string]any
		if err := json.Unmarshal(openapiJSON, &doc); err != nil {
			openapiNoBooksJSON = openapiJSON
			return
		}
		if paths, ok := doc["paths"].(map[string]any); ok {
			for p, raw := range paths {
				ops, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				for m, opRaw := range ops {
					if op, ok := opRaw.(map[string]any); ok && op["x-holyarrs-part"] == "books" {
						delete(ops, m)
					}
				}
				if len(ops) == 0 {
					delete(paths, p)
				}
			}
		}
		if out, err := json.MarshalIndent(doc, "", "  "); err == nil {
			openapiNoBooksJSON = out
		} else {
			openapiNoBooksJSON = openapiJSON
		}
	})
	return openapiNoBooksJSON
}

// openapi serves the file; under a URL base its server address is the base.
// While the held-back books switch is off, books routes are left out.
func (a *handlers) openapi(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	b := openapiJSON
	if !startup.FeatureOn(startup.Books) {
		b = openapiWithoutBooks()
	}
	if base := webserver.URLBaseFrom(r.Context()); base != "" {
		b = bytes.Replace(b, []byte(`"servers": [
    {
      "url": "/"`), []byte(`"servers": [
    {
      "url": "`+base+`/"`), 1)
	}
	_, _ = w.Write(b)
}

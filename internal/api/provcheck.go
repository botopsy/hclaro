package api

import (
	"net/http"

	"hclaro/internal/provcheck"
)

type providerChecksState struct {
	Available bool `json:"available"`
	Enabled   bool `json:"enabled"`
}

// providerCheckRoutes serve M36-04 Part B. The switch is session-wide (providers.json); a
// lookup runs only from POST .../run after an explicit click, and only while the switch is on.
func providerCheckRoutes(mux *http.ServeMux, svc *provcheck.Service) {
	mux.HandleFunc("GET /api/v1/provider-checks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, providerChecksState{svc != nil && !svc.Strict, svc.Enabled()})
	})
	if svc == nil {
		return
	}
	mux.HandleFunc("POST /api/v1/provider-checks/setting", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if err := svc.SetEnabled(body.Enabled); err != nil {
			reasonJSON(w, 403, "provider_checks_unavailable", err.Error())
			return
		}
		writeJSON(w, 200, providerChecksState{true, body.Enabled})
	})
	mux.HandleFunc("POST /api/v1/provider-checks/run", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		var body struct {
			Engine  string   `json:"engine"`
			Sources []string `json:"sources"`
		}
		if !decodeBody(w, r, &body) {
			return
		}
		if !svc.Enabled() {
			reasonJSON(w, 403, "provider_checks_off", "Provider version checks are off. Turn them on in Settings first.")
			return
		}
		if _, ok := provcheck.Registries[body.Engine]; !ok || len(body.Sources) == 0 || len(body.Sources) > provcheck.MaxSources {
			errorJSON(w, 400, "invalid_request")
			return
		}
		writeJSON(w, 200, map[string]any{"results": svc.Check(r.Context(), body.Engine, body.Sources)})
	})
}

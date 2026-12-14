package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"hclaro/internal/extplan"
	"hclaro/internal/ids"
	"hclaro/internal/operations"
	"hclaro/internal/plan"
	"hclaro/internal/projects"
	"hclaro/internal/security"
	"hclaro/internal/state"
	"hclaro/internal/tfpolicy"
	"hclaro/internal/workspace"
)

// externalInfo is what the page needs to say a plan was made elsewhere. The record carries no
// workspace, saved plan file, fingerprint or execution context.
type externalInfo struct {
	Name        string `json:"name"`
	EngineLabel string `json:"engineLabel"`
	Version     string `json:"version"`
	MadeAt      string `json:"madeAt,omitempty"`
	OpenedAt    string `json:"openedAt"`
	ExpiresAt   string `json:"expiresAt"`
}

// externalResponse has the shape of planResponse so the Plan Review page renders it, with
// "external" set and an apply status that is never available.
type externalResponse struct {
	*operations.Plan
	External           externalInfo           `json:"external"`
	EngineVersionLabel string                 `json:"currentEngineVersion"`
	ContextChanged     bool                   `json:"contextChanged"`
	Apply              operations.ApplyStatus `json:"apply"`
}

type externalSummary struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	OpenedAt string         `json:"openedAt"`
	Summary  map[string]int `json:"summary"`
	External externalInfo   `json:"external"`
}

func engineLabelOf(version string) string {
	if tfpolicy.Supported("terraform", version) && !tfpolicy.Supported("tofu", version) {
		return "Terraform"
	}
	// The plan document does not name the engine, and 1.6–1.13 exist in both.
	return "Terraform or OpenTofu"
}

func externalInfoOf(rec *extplan.Record) externalInfo {
	return externalInfo{rec.Name, engineLabelOf(rec.Version), rec.Version, rec.Review.Timestamp, rec.Opened.UTC().Format(time.RFC3339), rec.ExpiresAt().UTC().Format(time.RFC3339)}
}

func externalPlan(rec *extplan.Record) *operations.Plan {
	r := rec.Review
	created := rec.Opened.UTC().Format(time.RFC3339)
	if r.Timestamp != "" {
		created = r.Timestamp
	}
	return &operations.Plan{Review: r, ID: rec.ID, CreatedAt: created, EngineVersion: rec.Version, VarFiles: []string{}, Kind: "plan", Replace: []string{},
		Destructive: r.Summary[plan.Delete]+r.Summary[plan.Replace]+r.Summary[plan.Forget]+r.Unsupported > 0}
}

func externalOf(rec *extplan.Record) externalResponse {
	return externalResponse{externalPlan(rec), externalInfoOf(rec), rec.Version, false,
		operations.ApplyStatus{Code: "external_plan", Reason: "This plan was made elsewhere. Hclaro did not run it and cannot apply it."}}
}

// externalRoutes serves plans made elsewhere. They are a separate record type with their own
// routes: none of the plan, apply, cost, import or discard routes can name one, so the only
// writes here are opening and closing the in-memory review.
func externalRoutes(mux *http.ServeMux, deps *Services, store *workspace.Store, manager *operations.Manager, hub *projects.Hub) {
	// Routes read the field on each request, like the other services.
	open := func(w http.ResponseWriter) (*extplan.Store, bool) {
		if deps.External == nil {
			reasonJSON(w, 409, "external_unavailable", "Reviewing a plan made elsewhere is not available in this session.")
			return nil, false
		}
		return deps.External, true
	}
	lookup := func(w http.ResponseWriter, r *http.Request) (*extplan.Record, bool) {
		ext, ok := open(w)
		if !ok {
			return nil, false
		}
		id := r.PathValue("id")
		if ids.Valid(id) {
			if rec, ok := ext.Get(id); ok {
				return rec, true
			}
		}
		errorJSON(w, 404, "plan_not_found")
		return nil, false
	}
	mux.HandleFunc("POST /api/v1/external-plans", func(w http.ResponseWriter, r *http.Request) {
		// The guard allows this one route a body up to the plan limit; the server's read
		// timeout is lengthened to match.
		ext, ok := open(w)
		if !ok {
			return
		}
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(time.Minute))
		r.Body = http.MaxBytesReader(w, r.Body, security.MaxUpload)
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				reasonJSON(w, 413, "plan_too_large", fmt.Sprintf("This file is larger than the %d MiB limit.", state.MaxBytes>>20))
			} else {
				errorJSON(w, 400, "invalid_request")
			}
			return
		}
		name, _ := url.QueryUnescape(r.URL.Query().Get("name"))
		rec, err := ext.Add(name, raw)
		var refusal *extplan.RefusalError
		switch {
		case errors.As(err, &refusal):
			code := 422
			if refusal.Code == "plan_too_large" {
				code = 413
			}
			reasonJSON(w, code, refusal.Code, refusal.Message)
		case err != nil:
			reasonJSON(w, 500, "plan_not_opened", "The plan could not be opened.")
		default:
			writeJSON(w, 201, externalOf(rec))
		}
	})
	mux.HandleFunc("GET /api/v1/external-plans", func(w http.ResponseWriter, r *http.Request) {
		ext, ok := open(w)
		if !ok {
			return
		}
		out := []externalSummary{}
		for _, rec := range ext.List() {
			info := externalInfoOf(rec)
			out = append(out, externalSummary{rec.ID, rec.Name, info.OpenedAt, rec.Review.Summary, info})
		}
		writeJSON(w, 200, map[string]any{"plans": out})
	})
	mux.HandleFunc("GET /api/v1/external-plans/{id}", func(w http.ResponseWriter, r *http.Request) {
		if rec, ok := lookup(w, r); ok {
			writeJSON(w, 200, externalOf(rec))
		}
	})
	mux.HandleFunc("GET /api/v1/external-plans/{id}/changes/{change}", func(w http.ResponseWriter, r *http.Request) {
		rec, ok := lookup(w, r)
		if !ok {
			return
		}
		change := r.PathValue("change")
		detail, found := rec.Review.Details[change]
		if !ids.Valid(change) || !found {
			errorJSON(w, 404, "change_not_found")
			return
		}
		writeJSON(w, 200, detail)
	})
	mux.HandleFunc("POST /api/v1/external-plans/{id}/close", func(w http.ResponseWriter, r *http.Request) {
		var body struct{}
		ext, ok := open(w)
		if !ok || !decodeBody(w, r, &body) {
			return
		}
		if !ids.Valid(r.PathValue("id")) || !ext.Close(r.PathValue("id")) {
			errorJSON(w, 404, "plan_not_found")
			return
		}
		writeJSON(w, 200, map[string]bool{"closed": true})
	})
	mux.HandleFunc("GET /api/v1/external-plans/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		rec, ok := lookup(w, r)
		if !ok {
			return
		}
		format := r.URL.Query().Get("format")
		name := "hclaro-external-plan-" + time.Now().UTC().Format("20060102-150405")
		switch format {
		case "json":
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.json"`)
			writeJSON(w, 200, externalOf(rec))
		case "markdown":
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.md"`)
			_, _ = w.Write([]byte(externalMarkdown(rec)))
		default:
			errorJSON(w, 400, "invalid_format")
		}
	})
	// A note, not a link: how many of the plan's existing objects this workspace's state also has.
	mux.HandleFunc("GET /api/v1/external-plans/{id}/state-match", func(w http.ResponseWriter, r *http.Request) {
		rec, ok := lookup(w, r)
		if !ok {
			return
		}
		var snap workspace.Snapshot
		if cid := r.URL.Query().Get("context"); cid != "" {
			if hub == nil || len(cid) > 128 {
				reasonJSON(w, 404, "context_closed", "This workspace view is no longer open. Open the workspace again.")
				return
			}
			c, _, err := hub.Context(cid)
			if err != nil {
				reasonJSON(w, 404, "context_closed", "This workspace view is no longer open. Open the workspace again.")
				return
			}
			snap = c.Snapshot()
		} else if manager.Root() == "" {
			writeJSON(w, 200, map[string]bool{"available": false})
			return
		} else {
			snap = store.Get()
		}
		inState := map[string]bool{}
		for _, res := range snap.Index.Resources {
			inState[res.Address] = true
		}
		total, found := 0, 0
		seen := map[string]bool{}
		for _, c := range rec.Review.Changes {
			// A create is not in state yet, and a deposed object shares its address.
			if c.Action == plan.Create || c.Deposed != "" || seen[c.Address] {
				continue
			}
			seen[c.Address] = true
			total++
			if inState[c.Address] {
				found++
			}
		}
		writeJSON(w, 200, map[string]any{"available": snap.Status == "ready", "found": found, "total": total, "planEngineVersion": rec.Version, "workspaceEngineVersion": snap.Info.Version, "workspaceEngine": snap.Info.Engine})
	})
}

// externalMarkdown is the redacted export: counts, addresses and actions only, no values.
func externalMarkdown(rec *extplan.Record) string {
	var b strings.Builder
	info := externalInfoOf(rec)
	fmt.Fprintf(&b, "# External plan review\n\nMade elsewhere with %s %s", info.EngineLabel, info.Version)
	if info.MadeAt != "" {
		b.WriteString(" at " + info.MadeAt)
	}
	b.WriteString(". Hclaro did not run this plan and cannot apply it. Values are redacted.\n\n## Summary\n\n")
	actions := make([]string, 0, len(rec.Review.Summary))
	for a := range rec.Review.Summary {
		actions = append(actions, a)
	}
	sort.Strings(actions)
	for _, a := range actions {
		fmt.Fprintf(&b, "- %s: %d\n", a, rec.Review.Summary[a])
	}
	b.WriteString("\n## Resource changes\n\n")
	n := 0
	for _, c := range rec.Review.Changes {
		if c.Action != plan.NoOp {
			fmt.Fprintf(&b, "- `%s` %s\n", c.Address, c.Action)
			n++
		}
	}
	if n == 0 {
		b.WriteString("None.\n")
	}
	if len(rec.Review.Outputs) > 0 {
		b.WriteString("\n## Output changes\n\n")
		for _, o := range rec.Review.Outputs {
			if o.Action != plan.NoOp {
				fmt.Fprintf(&b, "- `%s` %s\n", o.Name, o.Action)
			}
		}
	}
	for _, w := range rec.Review.Warnings {
		b.WriteString("\n> " + w + "\n")
	}
	return b.String()
}

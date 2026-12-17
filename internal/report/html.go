package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"sort"

	"hclaro/internal/extplan"
	"hclaro/internal/plan"
	"hclaro/internal/preflight"
)

// The standalone HTML report has no comment-size limit, only a sane byte budget. Sections stop at
// whole rows or resources, so a cut report is always well-formed HTML.
const (
	MaxHTMLBytes     = 1 << 20
	htmlReserveBytes = 60000 // head, banners, CSS and closing tags
	maxHTMLAttnBytes = 20000
	maxHTMLOutBytes  = 40000
	maxHTMLWarning   = 300 // runes of one warning
)

// actionMeta gives each action a CSS class and a symbol, so an action is never shown by colour alone.
var actionMeta = map[string][2]string{
	plan.Delete: {"delete", "−"}, plan.Replace: {"replace", "±"}, plan.Update: {"update", "~"},
	plan.Create: {"create", "+"}, plan.Forget: {"forget", "⊘"}, plan.Read: {"read", "◦"}, plan.Unknown: {"unknown", "?"},
}

type badgeV struct{ Class, Symbol, Label string }

func badge(action string) badgeV {
	m, ok := actionMeta[action]
	if !ok {
		m = actionMeta[plan.Unknown]
	}
	return badgeV{m[0], m[1], clean(clip(action, 40))}
}

type attnV struct {
	Badge   badgeV
	Address string
	Deposed bool
	Forcing []string
}

type attrV struct {
	Path, Before, After string
	Forces              bool
}

type resV struct {
	Badge   badgeV
	Label   string
	Note    string
	Total   int
	Attrs   []attrV
	More    int
	Trunc   bool
	HasRows bool
}

type groupV struct {
	Title string
	Count int
	Badge badgeV
	Res   []template.HTML
}

type outV struct {
	Name, Before, After string
	Badge               badgeV
}

type pageV struct {
	Meta      []string
	Banners   []string
	Warnings  []string
	WarnMore  int
	Summary   [4]int
	Forget    int
	Imports   int
	Attn      template.HTML
	Groups    []groupV
	NoChanges bool
	MoreChg   int
	Outputs   template.HTML
}

type attnData struct {
	Rows []attnV
	More int
}

type outData struct {
	Rows []outV
	More int
}

var htmlT = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark"><title>Hclaro plan review</title>
<style>
:root{--bg:#F6F7F9;--surface:#FFFFFF;--border:#D5DAE1;--text:#151A21;--muted:#3C4552;--subtle:#5B6675;
--create:#2F6B1A;--create-bg:#E6F4DF;--update:#8A6100;--update-bg:#FBF1D4;--replace:#A6460C;--replace-bg:#FCEADC;--destroy:#B42318;--destroy-bg:#FDE8E6;--read:#4338CA;
--mono:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace}
@media (prefers-color-scheme:dark){:root{--bg:#0E1116;--surface:#141920;--border:#232A33;--text:#E6E8EB;--muted:#B4BCC6;--subtle:#8B949E;
--create:#9BE37A;--create-bg:#13240F;--update:#F2CC60;--update-bg:#2A2410;--replace:#F0A35E;--replace-bg:#2D1C10;--destroy:#F08A7E;--destroy-bg:#2E1515;--read:#A5B4FC}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
main{max-width:960px;margin:0 auto;padding:16px}
h1{font-size:1.5rem;margin:0 0 4px}h2{font-size:1.15rem;margin:24px 0 8px}h3{font-size:1rem;margin:16px 0 8px;display:flex;gap:8px;align-items:center;flex-wrap:wrap}
.meta{color:var(--subtle);margin:0 0 12px;overflow-wrap:anywhere}
code{font-family:var(--mono);font-size:.9em;overflow-wrap:anywhere}
.banner{border:1px solid var(--destroy);border-left-width:4px;background:var(--destroy-bg);padding:8px 12px;margin:8px 0;border-radius:4px;overflow-wrap:anywhere}
.warn{border-color:var(--update);background:var(--update-bg)}
.summary{display:grid;grid-template-columns:repeat(auto-fit,minmax(110px,1fr));gap:8px;margin:8px 0}
.summary div{background:var(--surface);border:1px solid var(--border);border-radius:6px;padding:8px 12px}
.summary b{display:block;font-size:1.4rem}
.badge{display:inline-block;font-weight:600;font-size:.8rem;padding:1px 8px;border-radius:999px;border:1px solid currentColor;white-space:nowrap}
.badge.create{color:var(--create);background:var(--create-bg)}.badge.update{color:var(--update);background:var(--update-bg)}
.badge.replace{color:var(--replace);background:var(--replace-bg)}.badge.delete,.badge.unknown{color:var(--destroy);background:var(--destroy-bg)}
.badge.read{color:var(--read)}.badge.forget{color:var(--muted)}
ul{padding-left:20px;margin:8px 0}li{margin:4px 0;overflow-wrap:anywhere}
.res{background:var(--surface);border:1px solid var(--border);border-radius:6px;margin:6px 0;padding:6px 10px;overflow-wrap:anywhere}
summary{cursor:pointer}
.scroll{overflow-x:auto}
table{border-collapse:collapse;width:100%;margin:8px 0;font-size:.9em}
th,td{border-bottom:1px solid var(--border);padding:4px 8px;text-align:left;vertical-align:top;overflow-wrap:anywhere}
th{color:var(--muted)}
.note{color:var(--subtle);font-style:italic}
footer{margin-top:24px;padding-top:8px;border-top:1px solid var(--border);color:var(--subtle)}
</style></head><body><main>
<h1>Hclaro plan review</h1>
<p class="meta">{{range $i, $m := .Meta}}{{if $i}} · {{end}}{{$m}}{{end}}</p>
{{range .Banners}}<div class="banner" role="alert">{{.}}</div>
{{end}}{{range .Warnings}}<div class="banner warn">{{.}}</div>
{{end}}{{if .WarnMore}}<div class="banner warn note">{{.WarnMore}} more warnings not shown.</div>
{{end}}<h2>Summary</h2>
<div class="summary"><div>Added<b>{{index .Summary 0}}</b></div><div>Changed<b>{{index .Summary 1}}</b></div><div>Destroyed<b>{{index .Summary 2}}</b></div><div>Replaced<b>{{index .Summary 3}}</b></div></div>
{{if .Forget}}<p>Stop managing (kept in the cloud): {{.Forget}}</p>
{{end}}{{if .Imports}}<p>Imports: {{.Imports}}</p>
{{end}}{{.Attn}}<h2>All changes</h2>
{{if .NoChanges}}<p>No changes.</p>
{{end}}{{range .Groups}}<section><h3>{{template "badge" .Badge}} {{.Title}} ({{.Count}})</h3>
{{range .Res}}{{.}}{{end}}</section>
{{end}}{{if .MoreChg}}<p class="note">{{.MoreChg}} more changes not shown.</p>
{{end}}{{.Outputs}}<footer>Generated by hclaro.</footer>
</main></body></html>
{{define "badge"}}<span class="badge {{.Class}}">{{.Symbol}} {{.Label}}</span>{{end}}
{{define "attn"}}<h2>Needs attention</h2>
<ul>
{{range .Rows}}<li>{{template "badge" .Badge}} <code>{{.Address}}</code>{{if .Deposed}} (deposed){{else if .Forcing}} — replacement forced by {{range $i, $p := .Forcing}}{{if $i}}, {{end}}<code>{{$p}}</code>{{end}}{{end}}</li>
{{end}}{{if .More}}<li class="note">{{.More}} more not shown.</li>
{{end}}</ul>
{{end}}
{{define "res"}}{{if .HasRows}}<details class="res"><summary>{{template "badge" .Badge}} <code>{{.Label}}</code> — {{.Total}} attribute(s)</summary>
<div class="scroll"><table><thead><tr><th>Attribute</th><th>Before</th><th>After</th></tr></thead><tbody>
{{range .Attrs}}<tr><td><code>{{.Path}}</code>{{if .Forces}} <strong>(forces replacement)</strong>{{end}}</td><td><code>{{.Before}}</code></td><td><code>{{.After}}</code></td></tr>
{{end}}</tbody></table></div>
{{if .More}}<p class="note">{{.More}} more attributes not shown.</p>
{{else if .Trunc}}<p class="note">The engine output was truncated; more attributes exist.</p>
{{end}}</details>
{{else}}<div class="res">{{template "badge" .Badge}} <code>{{.Label}}</code>{{if .Note}} <span class="note">{{.Note}}</span>{{end}}</div>
{{end}}{{end}}
{{define "outs"}}<h2>Outputs</h2>
<div class="scroll"><table><thead><tr><th>Output</th><th>Action</th><th>Before</th><th>After</th></tr></thead><tbody>
{{range .Rows}}<tr><td><code>{{.Name}}</code></td><td>{{template "badge" .Badge}}</td><td><code>{{.Before}}</code></td><td><code>{{.After}}</code></td></tr>
{{end}}</tbody></table></div>
{{if .More}}<p class="note">{{.More}} more outputs not shown.</p>
{{end}}{{end}}`))

// exec renders a named sub-template. The result is html/template output, so it is already escaped
// and safe to embed in the page as template.HTML.
func exec(name string, data any) template.HTML {
	var b bytes.Buffer
	if err := htmlT.ExecuteTemplate(&b, name, data); err != nil {
		return "" // static templates over plain data: unreachable; fail closed with no content
	}
	return template.HTML(b.String())
}

// htmlBudget is MaxHTMLBytes; a variable only so a test can reach the cut with a small plan.
var htmlBudget = MaxHTMLBytes

// HTML writes the review of rec as one standalone, script-free HTML document. Output depends only
// on the arguments. Plan text is escaped by html/template; values come only from redacted rows.
func HTML(w io.Writer, rec *extplan.Record, impact preflight.Impact) error {
	if rec == nil {
		return fmt.Errorf("report: nil record")
	}
	r := rec.Review
	p := pageV{Forget: r.Summary[plan.Forget], Imports: r.Imports,
		Summary: [4]int{r.Summary[plan.Create], r.Summary[plan.Update], r.Summary[plan.Delete], r.Summary[plan.Replace]}}
	p.Meta = []string{"Engine version " + clean(clip(rec.Version, 40))}
	if r.Timestamp != "" {
		p.Meta = append(p.Meta, "plan time "+clean(clip(r.Timestamp, 40)))
	}
	if rec.Name != "" {
		p.Meta = append(p.Meta, "file "+clean(clip(rec.Name, maxAddressRunes)))
	}
	if r.Incomplete || r.Errored {
		p.Banners = append(p.Banners, "Incomplete plan. The engine reported this plan as errored or incomplete. It cannot be applied and this list may be missing changes.")
	}
	if r.Unsupported > 0 {
		p.Banners = append(p.Banners, fmt.Sprintf("Unsupported actions. %d change(s) use an action combination Hclaro does not recognize. Treat them as destructive.", r.Unsupported))
	}
	if r.Deferred > 0 {
		p.Banners = append(p.Banners, fmt.Sprintf("Deferred changes. %d change(s) were postponed by the engine and are not shown.", r.Deferred))
	}
	for i, wn := range r.Warnings {
		if i == MaxWarnings {
			p.WarnMore = len(r.Warnings) - MaxWarnings
			break
		}
		p.Warnings = append(p.Warnings, clean(clip(wn, maxHTMLWarning)))
	}

	// Index changes by address AND action so a high-risk row names what forces its own replacement.
	byAddr := map[[2]string]plan.Change{}
	for _, c := range r.Changes {
		k := [2]string{c.Address, c.Action}
		if c.Deposed == "" && byAddr[k].ID == "" {
			byAddr[k] = c
		}
	}
	if len(impact.HighRisk) > 0 {
		risky := append([]preflight.Resource(nil), impact.HighRisk...)
		sort.SliceStable(risky, func(i, j int) bool {
			if risky[i].Address != risky[j].Address {
				return risky[i].Address < risky[j].Address
			}
			return risky[i].Action < risky[j].Action
		})
		var rows []attnV
		size, more := 0, 0
		for i, h := range risky {
			row := attnV{Badge: badge(h.Action), Address: clean(clip(h.Address, maxAddressRunes)), Deposed: h.Deposed}
			if !h.Deposed {
				if c, ok := byAddr[[2]string{h.Address, h.Action}]; ok {
					row.Forcing = htmlForcing(r.Details[c.ID].Attributes)
				}
			}
			n := len(exec("attn", attnData{Rows: []attnV{row}}))
			if i == MaxAttention || size+n > maxHTMLAttnBytes {
				more = len(risky) - i
				break
			}
			size += n
			rows = append(rows, row)
		}
		p.Attn = exec("attn", attnData{rows, more})
	}
	p.Outputs = htmlOutputs(r.Outputs)

	groups := map[string][]plan.Change{}
	known := map[string]bool{}
	for _, g := range groupOrder {
		known[g.action] = true
	}
	total := 0
	for _, c := range r.Changes {
		if c.Action == plan.NoOp {
			continue
		}
		a := c.Action
		if !known[a] {
			a = plan.Unknown
		}
		groups[a] = append(groups[a], c)
		total++
	}
	p.NoChanges = total == 0
	budget := htmlBudget - htmlReserveBytes - len(p.Attn) - len(p.Outputs)
	used, shown, rows := 0, 0, 0
groups:
	for _, g := range groupOrder {
		cs := groups[g.action]
		if len(cs) == 0 {
			continue
		}
		sort.SliceStable(cs, func(i, j int) bool {
			if cs[i].Address != cs[j].Address {
				return cs[i].Address < cs[j].Address
			}
			return cs[i].Deposed < cs[j].Deposed
		})
		gv := groupV{Title: g.title, Count: len(cs), Badge: badge(g.action)}
		for _, c := range cs {
			rowsAfter := rows
			blk := htmlResource(c, r.Details[c.ID], &rowsAfter)
			// Stop everything, not just this group, so no later header is left without rows.
			if shown == MaxResources || used+len(blk) > budget {
				if len(gv.Res) > 0 { // a header is only printed with rows under it
					p.Groups = append(p.Groups, gv)
				}
				break groups
			}
			gv.Res = append(gv.Res, blk)
			used += len(blk)
			rows = rowsAfter
			shown++
		}
		p.Groups = append(p.Groups, gv)
	}
	p.MoreChg = total - shown

	var out bytes.Buffer
	if err := htmlT.Execute(&out, p); err != nil {
		return err
	}
	_, err := w.Write(out.Bytes())
	return err
}

func htmlResource(c plan.Change, d plan.Detail, rows *int) template.HTML {
	label := c.Address
	if c.Deposed != "" {
		label += " (deposed)"
	}
	rv := resV{Badge: badge(c.Action), Label: clean(clip(label, maxAddressRunes))}
	attrs := d.Attributes
	budget := MaxAttrRows - *rows
	if len(attrs) == 0 || budget <= 0 {
		switch {
		case len(attrs) > 0:
			rv.Note = "(attributes not shown)"
		case d.Truncated:
			rv.Note = "(engine output truncated; attributes not shown)"
		}
		return exec("res", rv)
	}
	n := min(len(attrs), MaxAttrsPerRes, budget)
	*rows += n
	rv.HasRows, rv.Total, rv.More, rv.Trunc = true, len(attrs), len(attrs)-n, d.Truncated
	for _, a := range attrs[:n] {
		rv.Attrs = append(rv.Attrs, attrV{Path: clean(clip(a.Path, maxAddressRunes)), Forces: a.ForcesReplacement,
			Before: htmlValue(a.Before, a.Sensitive, false, a.Kind == "added"), After: htmlValue(a.After, a.Sensitive, a.Unknown, a.Kind == "removed")})
	}
	return exec("res", rv)
}

func htmlOutputs(outs []plan.Output) template.HTML {
	var list []plan.Output
	for _, o := range outs {
		if o.Action != plan.NoOp {
			list = append(list, o)
		}
	}
	if len(list) == 0 {
		return ""
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	var rows []outV
	size, more := 0, 0
	for i, o := range list {
		row := outV{Name: clean(clip(o.Name, maxAddressRunes)), Badge: badge(o.Action),
			Before: htmlValue(o.Before, o.Sensitive, false, o.Action == plan.Create), After: htmlValue(o.After, o.Sensitive, o.Unknown, o.Action == plan.Delete)}
		n := (len(row.Name)+len(row.Before)+len(row.After))*6 + 300 // *6: worst-case escaping growth
		if i == MaxOutputs || size+n > maxHTMLOutBytes {
			more = len(list) - i
			break
		}
		size += n
		rows = append(rows, row)
	}
	return exec("outs", outData{rows, more})
}

func htmlForcing(attrs []plan.AttributeChange) []string {
	var out []string
	for _, a := range attrs {
		if a.ForcesReplacement {
			if len(out) == 5 {
				return append(out, "…")
			}
			out = append(out, clean(clip(a.Path, maxAddressRunes)))
		}
	}
	return out
}

// htmlValue renders one already-redacted attribute side as plain text; html/template escapes it.
// Sensitive values are never printed.
func htmlValue(v any, sensitive, unknown, absent bool) string {
	switch {
	case sensitive:
		return sensitiveText
	case unknown:
		return unknownText
	case absent && v == nil:
		return noneText
	}
	raw, err := json.Marshal(v) // maps marshal with sorted keys: deterministic
	if err != nil {
		return "(unrenderable)"
	}
	return clean(clip(string(raw), MaxValueRunes))
}

package report

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"hclaro/internal/extplan"
	"hclaro/internal/plan"
	"hclaro/internal/preflight"
)

// JSON report limits (M37-07). The row caps are shared with the Markdown report; the byte budget is
// its own because a JSON consumer is not bound by the 65,536-character comment limit.
const (
	// SchemaV1 is the schema identifier. Within v1 fields are only ever added, never removed or renamed.
	SchemaV1 = "hclaro.ci/v1"
	// MaxJSONBytes bounds the whole document (indented). Changes are cut at a whole resource and counted.
	MaxJSONBytes = 1 << 20

	maxJSONValueBytes = 2000 // compact bytes of one attribute or output value
	maxJSONDepth      = 12
)

// Doc is the v1 JSON report. Field order is the key order of the output.
type Doc struct {
	Schema        string      `json:"schema"`
	Tool          string      `json:"tool"`
	EngineVersion string      `json:"engineVersion"`
	PlanTime      string      `json:"planTime,omitempty"`
	File          string      `json:"file,omitempty"`
	Summary       JSONSummary `json:"summary"`
	Attention     []Attention `json:"attention"`
	Changes       []JChange   `json:"changes"`
	Outputs       []JOutput   `json:"outputs"`
	Warnings      []string    `json:"warnings"`
	Truncated     Truncated   `json:"truncated"`
}

// JSONSummary counts changes by action, plus the flags a gate needs.
type JSONSummary struct {
	Added       int  `json:"added"`
	Changed     int  `json:"changed"`
	Destroyed   int  `json:"destroyed"`
	Replaced    int  `json:"replaced"`
	Forgotten   int  `json:"forgotten"`
	Imports     int  `json:"imports"`
	Unsupported int  `json:"unsupported"`
	Deferred    int  `json:"deferred"`
	Incomplete  bool `json:"incomplete"`
}

// Attention is one high-risk change.
type Attention struct {
	Action   string   `json:"action"`
	Address  string   `json:"address"`
	Deposed  bool     `json:"deposed,omitempty"`
	ForcedBy []string `json:"forcedBy,omitempty"`
}

// JChange is plan.Change (same JSON tags) plus its redacted attribute rows.
type JChange struct {
	plan.Change
	Attributes          []JAttribute `json:"attributes"`
	AttributesOmitted   int          `json:"attributesOmitted,omitempty"`
	AttributesTruncated bool         `json:"attributesTruncated,omitempty"`
}

// JAttribute is plan.AttributeChange (same JSON tags). ValueTruncated marks a value too large to include.
type JAttribute struct {
	plan.AttributeChange
	ValueTruncated bool `json:"valueTruncated,omitempty"`
}

// JOutput is plan.Output (same JSON tags).
type JOutput struct {
	plan.Output
	ValueTruncated bool `json:"valueTruncated,omitempty"`
}

// Truncated reports what each cap left out. All counts are always present.
type Truncated struct {
	Attention  int `json:"attention"`
	Changes    int `json:"changes"`
	Attributes int `json:"attributes"`
	Outputs    int `json:"outputs"`
	Warnings   int `json:"warnings"`
}

// JSON writes the review of rec as an indented JSON document (schema hclaro.ci/v1). Output depends
// only on the arguments. Attribute values come only from the redacted Review.Details attributes;
// sensitive ones carry null, unknown ones null with "unknown": true. Detail.Before/After are never read.
func JSON(w io.Writer, rec *extplan.Record, impact preflight.Impact) error {
	if rec == nil {
		return fmt.Errorf("report: nil record")
	}
	r := rec.Review
	d := Doc{Schema: SchemaV1, Tool: "hclaro", EngineVersion: jclip(rec.Version, 40), PlanTime: jclip(r.Timestamp, 40),
		File: jclip(rec.Name, maxAddressRunes), Attention: []Attention{}, Changes: []JChange{}, Outputs: []JOutput{}, Warnings: []string{},
		Summary: JSONSummary{Added: r.Summary[plan.Create], Changed: r.Summary[plan.Update], Destroyed: r.Summary[plan.Delete],
			Replaced: r.Summary[plan.Replace], Forgotten: r.Summary[plan.Forget], Imports: r.Imports, Unsupported: r.Unsupported,
			Deferred: r.Deferred, Incomplete: r.Incomplete || r.Errored}}

	for i, s := range r.Warnings {
		if i == MaxWarnings {
			d.Truncated.Warnings = len(r.Warnings) - i
			break
		}
		d.Warnings = append(d.Warnings, jclip(s, maxWarningRunes))
	}

	byAddr := map[[2]string]plan.Change{}
	for _, c := range r.Changes {
		k := [2]string{c.Address, c.Action}
		if c.Deposed == "" && byAddr[k].ID == "" {
			byAddr[k] = c
		}
	}
	risky := append([]preflight.Resource(nil), impact.HighRisk...)
	sort.SliceStable(risky, func(i, j int) bool {
		if risky[i].Address != risky[j].Address {
			return risky[i].Address < risky[j].Address
		}
		return risky[i].Action < risky[j].Action
	})
	for i, h := range risky {
		if i == MaxAttention {
			d.Truncated.Attention = len(risky) - i
			break
		}
		a := Attention{Action: jclip(h.Action, 40), Address: jclip(h.Address, maxAddressRunes), Deposed: h.Deposed}
		if c, ok := byAddr[[2]string{h.Address, h.Action}]; ok && !h.Deposed {
			for _, at := range r.Details[c.ID].Attributes {
				if at.ForcesReplacement {
					if len(a.ForcedBy) == 5 {
						break
					}
					a.ForcedBy = append(a.ForcedBy, jclip(at.Path, maxAddressRunes))
				}
			}
		}
		d.Attention = append(d.Attention, a)
	}

	outs := make([]plan.Output, 0, len(r.Outputs))
	for _, o := range r.Outputs {
		if o.Action != plan.NoOp {
			outs = append(outs, o)
		}
	}
	sort.SliceStable(outs, func(i, j int) bool { return outs[i].Name < outs[j].Name })
	for i, o := range outs {
		if i == MaxOutputs {
			d.Truncated.Outputs = len(outs) - i
			break
		}
		jo := JOutput{Output: plan.Output{Name: jclip(o.Name, maxAddressRunes), Actions: jclips(o.Actions), Action: jclip(o.Action, 40),
			Unknown: o.Unknown, Sensitive: o.Sensitive}}
		if !o.Sensitive { // sensitive: no value at all
			var t1, t2 bool
			jo.Before, t1 = jvalue(o.Before)
			if !o.Unknown {
				jo.After, t2 = jvalue(o.After)
			}
			jo.ValueTruncated = t1 || t2
		}
		d.Outputs = append(d.Outputs, jo)
	}

	// Riskiest group first, so the byte budget drops creates and reads before a delete.
	rank := map[string]int{}
	for i, g := range groupOrder {
		rank[g.action] = i
	}
	rk := func(a string) int {
		if n, ok := rank[a]; ok {
			return n
		}
		return rank[plan.Unknown]
	}
	var cs []plan.Change
	for _, c := range r.Changes {
		if c.Action != plan.NoOp {
			cs = append(cs, c)
		}
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if ri, rj := rk(cs[i].Action), rk(cs[j].Action); ri != rj {
			return ri < rj
		}
		if cs[i].Address != cs[j].Address {
			return cs[i].Address < cs[j].Address
		}
		return cs[i].Deposed < cs[j].Deposed
	})

	// Budget: what the document needs with no changes, plus slack for the closing syntax.
	fixed, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	budget := MaxJSONBytes - len(fixed) - 1024
	rows := 0
	for i, c := range cs {
		if i == MaxResources {
			d.Truncated.Changes = len(cs) - i
			break
		}
		jc := jchange(c, r.Details[c.ID], MaxAttrRows-rows)
		raw, err := json.MarshalIndent(jc, "    ", "  ")
		if err != nil {
			return err
		}
		if len(raw)+6 > budget {
			d.Truncated.Changes = len(cs) - i
			break
		}
		budget -= len(raw) + 6
		rows += len(jc.Attributes)
		d.Truncated.Attributes += jc.AttributesOmitted
		d.Changes = append(d.Changes, jc)
	}

	out, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(out, '\n'))
	return err
}

func jchange(c plan.Change, det plan.Detail, rowBudget int) JChange {
	c.ID, c.Address, c.PreviousAddress = jclip(c.ID, maxAddressRunes), jclip(c.Address, maxAddressRunes), jclip(c.PreviousAddress, maxAddressRunes)
	c.Module, c.Mode, c.Type, c.Name = jclip(c.Module, maxAddressRunes), jclip(c.Mode, 40), jclip(c.Type, maxAddressRunes), jclip(c.Name, maxAddressRunes)
	c.Provider, c.Deposed, c.Reason, c.Action = jclip(c.Provider, maxAddressRunes), jclip(c.Deposed, maxAddressRunes), jclip(c.Reason, 80), jclip(c.Action, 40)
	c.Actions = jclips(c.Actions)
	if c.Index != nil {
		c.Index, _ = jvalue(c.Index)
	}
	jc := JChange{Change: c, Attributes: []JAttribute{}, AttributesTruncated: det.Truncated}
	n := max(0, min(len(det.Attributes), MaxAttrsPerRes, rowBudget))
	jc.AttributesOmitted = len(det.Attributes) - n
	for _, a := range det.Attributes[:n] {
		ja := JAttribute{AttributeChange: plan.AttributeChange{Path: jclip(a.Path, maxAddressRunes), Kind: jclip(a.Kind, 40),
			Unknown: a.Unknown, Sensitive: a.Sensitive, ForcesReplacement: a.ForcesReplacement}}
		if !a.Sensitive { // sensitive: no value at all, not even a hint of one
			var t1, t2 bool
			ja.Before, t1 = jvalue(a.Before)
			if !a.Unknown {
				ja.After, t2 = jvalue(a.After)
			}
			ja.ValueTruncated = t1 || t2
		}
		jc.Attributes = append(jc.Attributes, ja)
	}
	return jc
}

// jvalue returns v with control and format characters removed and long strings clipped. A value
// over maxJSONValueBytes, or nested deeper than maxJSONDepth, becomes null and reports true.
func jvalue(v any) (any, bool) {
	out, ok := jwalk(v, 0)
	if !ok {
		return nil, true
	}
	if raw, err := json.Marshal(out); err != nil || len(raw) > maxJSONValueBytes {
		return nil, true
	}
	return out, false
}

func jwalk(v any, depth int) (any, bool) {
	if depth > maxJSONDepth {
		return nil, false
	}
	switch x := v.(type) {
	case string:
		return jclip(x, MaxValueRunes), true
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			var ok bool
			if out[i], ok = jwalk(e, depth+1); !ok {
				return nil, false
			}
		}
		return out, true
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			var ok bool
			// shortcut: keys that collide after cleaning overwrite each other, only if hostile.
			if out[jclip(k, maxAddressRunes)], ok = jwalk(e, depth+1); !ok {
				return nil, false
			}
		}
		return out, true
	}
	return v, true // numbers, bools, nil
}

func jclip(s string, n int) string { return clip(clean(s), n) }

func jclips(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = jclip(s, 40)
	}
	return out
}

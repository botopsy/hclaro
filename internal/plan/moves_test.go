package plan

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type fakeRC struct {
	addr, module, name string
	index              any
	typ                string
	actions            []string
	before, after      map[string]any
	unknown            map[string]any
}

func planJSON(t *testing.T, rcs ...fakeRC) []byte {
	t.Helper()
	var changes []map[string]any
	for _, r := range rcs {
		typ := r.typ
		if typ == "" {
			typ = "aws_s3_bucket"
		}
		c := map[string]any{"address": r.addr, "mode": "managed", "type": typ, "name": r.name, "provider_name": "registry.terraform.io/hashicorp/aws",
			"change": map[string]any{"actions": r.actions, "before": r.before, "after": r.after, "after_unknown": r.unknown}}
		if r.module != "" {
			c["module_address"] = r.module
		}
		if r.index != nil {
			c["index"] = r.index
		}
		changes = append(changes, c)
	}
	b, err := json.Marshal(map[string]any{"format_version": "1.2", "terraform_version": "1.17.2", "planned_values": map[string]any{}, "resource_changes": changes})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func del(addr, name string, before map[string]any) fakeRC {
	return fakeRC{addr: addr, name: name, actions: []string{"delete"}, before: before}
}

func add(addr, name string, after map[string]any) fakeRC {
	return fakeRC{addr: addr, name: name, actions: []string{"create"}, after: after, unknown: map[string]any{"id": true, "arn": true}}
}

func suggestions(t *testing.T, rcs ...fakeRC) []MoveSuggestion {
	t.Helper()
	r, err := Parse(planJSON(t, rcs...))
	if err != nil {
		t.Fatal(err)
	}
	return r.MoveSuggestions
}

func TestSuggestRename(t *testing.T) {
	canary := "canary-bucket-value-7731"
	got := suggestions(t,
		del("aws_s3_bucket.logs", "logs", map[string]any{"id": "x", "bucket": canary, "acl": "private", "force_destroy": true}),
		add("aws_s3_bucket.app_logs", "app_logs", map[string]any{"bucket": canary, "acl": "private", "force_destroy": true}))
	if len(got) != 1 || got[0].From != "aws_s3_bucket.logs" || got[0].To != "aws_s3_bucket.app_logs" || got[0].Confidence != "high" {
		t.Fatalf("got %+v", got)
	}
	if got[0].Reasons[0] != ReasonIdentity || got[0].Reasons[1] != ReasonRenamed {
		t.Fatalf("reasons %v", got[0].Reasons)
	}
	r, _ := Parse(planJSON(t,
		del("aws_s3_bucket.logs", "logs", map[string]any{"bucket": canary, "acl": "private", "force_destroy": true}),
		add("aws_s3_bucket.app_logs", "app_logs", map[string]any{"bucket": canary, "acl": "private", "force_destroy": true})))
	b, _ := json.Marshal(r)
	// The raw value is also present in the redacted detail map (not serialized); the wire review must not carry it in suggestions.
	b, _ = json.Marshal(r.MoveSuggestions)
	if strings.Contains(string(b), canary) {
		t.Fatalf("raw value leaked into suggestions: %s", b)
	}
}

func TestSuggestIndexAndModule(t *testing.T) {
	attrs := func() map[string]any {
		return map[string]any{"bucket": "b", "acl": "private", "tags": map[string]any{"a": "1"}}
	}
	idx := add("aws_s3_bucket.x[0]", "x", attrs())
	idx.index = 0
	got := suggestions(t, del("aws_s3_bucket.x", "x", attrs()), idx)
	if len(got) != 1 || got[0].Reasons[len(got[0].Reasons)-1] != ReasonIndexAdded {
		t.Fatalf("index: %+v", got)
	}
	mod := add("module.m.aws_s3_bucket.x", "x", attrs())
	mod.module = "module.m"
	got = suggestions(t, del("aws_s3_bucket.x", "x", attrs()), mod)
	if len(got) != 1 || got[0].Reasons[len(got[0].Reasons)-1] != ReasonModule {
		t.Fatalf("module: %+v", got)
	}
}

func TestSuggestPairsDistinctAndSkipsAmbiguous(t *testing.T) {
	mk := func(n string) map[string]any {
		return map[string]any{"bucket": n, "acl": "private", "force_destroy": true}
	}
	got := suggestions(t,
		del("aws_s3_bucket.a", "a", mk("one")), del("aws_s3_bucket.b", "b", mk("two")),
		add("aws_s3_bucket.c", "c", mk("two")), add("aws_s3_bucket.d", "d", mk("one")))
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	pairs := map[string]string{}
	for _, s := range got {
		pairs[s.From] = s.To
	}
	if pairs["aws_s3_bucket.a"] != "aws_s3_bucket.d" || pairs["aws_s3_bucket.b"] != "aws_s3_bucket.c" {
		t.Fatalf("pairs %v", pairs)
	}
	// One delete, two identical creates: a tie, nothing offered.
	got = suggestions(t, del("aws_s3_bucket.a", "a", mk("one")), add("aws_s3_bucket.c", "c", mk("one")), add("aws_s3_bucket.d", "d", mk("one")))
	if len(got) != 0 {
		t.Fatalf("tie must not suggest: %+v", got)
	}
}

func TestSuggestThresholdsAndExclusions(t *testing.T) {
	cases := []struct {
		name          string
		before, after map[string]any
		typ           string
		want          string
	}{
		{"unrelated", map[string]any{"bucket": "a", "acl": "x", "region": "r"}, map[string]any{"bucket": "b", "acl": "y", "region": "q"}, "", ""},
		{"identity but little else", map[string]any{"bucket": "a", "acl": "x", "region": "r", "z": 1}, map[string]any{"bucket": "a", "acl": "y", "region": "q", "z": 2}, "", ""},
		{"most equal medium", map[string]any{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5}, map[string]any{"a": 1, "b": 2, "c": 3, "d": 9, "e": 8}, "", "medium"},
		{"most equal high", map[string]any{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5}, map[string]any{"a": 1, "b": 2, "c": 3, "d": 4, "e": 8}, "", "high"},
		{"too few attributes", map[string]any{"a": 1, "b": 2}, map[string]any{"a": 1, "b": 2}, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := suggestions(t, del("aws_s3_bucket.a", "a", c.before), add("aws_s3_bucket.b", "b", c.after))
			switch {
			case c.want == "" && len(got) != 0, c.want != "" && (len(got) != 1 || got[0].Confidence != c.want):
				t.Fatalf("want %q got %+v", c.want, got)
			}
		})
	}
	same := map[string]any{"bucket": "b", "acl": "p", "x": 1}
	other := add("aws_sqs_queue.b", "b", same)
	other.typ = "aws_sqs_queue"
	if got := suggestions(t, del("aws_s3_bucket.a", "a", same), other); len(got) != 0 {
		t.Fatalf("different types must not pair: %+v", got)
	}
	repl := del("aws_s3_bucket.a", "a", same)
	repl.actions = []string{"delete", "create"}
	if got := suggestions(t, repl, add("aws_s3_bucket.b", "b", same)); len(got) != 0 {
		t.Fatalf("replace must not pair: %+v", got)
	}
}

func TestSuggestCapped(t *testing.T) {
	var rcs []fakeRC
	for i := 0; i < maxSuggestions+10; i++ {
		v := map[string]any{"bucket": fmt.Sprintf("b%d", i), "acl": "private", "force_destroy": true}
		rcs = append(rcs, del(fmt.Sprintf("aws_s3_bucket.d%d", i), fmt.Sprintf("d%d", i), v), add(fmt.Sprintf("aws_s3_bucket.c%d", i), fmt.Sprintf("c%d", i), v))
	}
	if got := suggestions(t, rcs...); len(got) != maxSuggestions {
		t.Fatalf("got %d", len(got))
	}
}

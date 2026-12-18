package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hclaro/internal/extplan"
)

// Helpers (rc, change, doc, impactOf, update, create...) come from markdown_test.go, same package.

func renderJSON(t *testing.T, raw []byte) string {
	t.Helper()
	rec, err := extplan.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	rec.Name = "plan.json"
	rec.Opened = time.Unix(0, 0)
	var b bytes.Buffer
	if err := JSON(&b, rec, impactOf(rec)); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func jsonCases() map[string][]byte {
	return map[string][]byte{
		"no-changes": doc(nil, nil),
		"create":     doc([]rc{change("aws_s3_bucket.logs", create, nil, rc{"bucket": "logs", "region": "eu-central-1"}, rc{"arn": true}, rc{}, nil)}, nil),
		"update":     doc([]rc{change("aws_s3_bucket.logs", update_, rc{"bucket": "logs", "acl": "private"}, rc{"bucket": "logs", "acl": "public-read"}, rc{}, rc{}, nil)}, nil),
		"delete":     doc([]rc{change("aws_s3_bucket.logs", del, rc{"bucket": "logs"}, nil, rc{}, rc{}, nil)}, nil),
		"replace":    doc([]rc{change("aws_instance.web", repl, rc{"ami": "ami-1", "type": "t3.micro"}, rc{"ami": "ami-2", "type": "t3.micro"}, rc{}, rc{}, [][]any{{"ami"}})}, nil),
		"mixed": doc([]rc{
			change("aws_s3_bucket.b", create, nil, rc{"bucket": "b"}, rc{}, rc{}, nil),
			change("aws_s3_bucket.a", create, nil, rc{"bucket": "a"}, rc{}, rc{}, nil),
			change("aws_vpc.main", update_, rc{"cidr": "10.0.0.0/16"}, rc{"cidr": "10.1.0.0/16"}, rc{}, rc{}, nil),
			change("aws_instance.old", del, rc{"ami": "ami-1"}, nil, rc{}, rc{}, nil),
			change("aws_instance.web", repl, rc{"ami": "ami-1"}, rc{"ami": "ami-2"}, rc{}, rc{}, [][]any{{"ami"}}),
			change("aws_noop.x", []string{"no-op"}, rc{"a": 1}, rc{"a": 1}, rc{}, rc{}, nil),
		}, rc{"output_changes": rc{"url": rc{"actions": []string{"create"}, "before": nil, "after": "https://example.test", "after_unknown": false}}}),
		"nested-modules": doc([]rc{
			change("module.net.module.sub.aws_subnet.main[0]", create, nil, rc{"cidr": "10.0.1.0/24"}, rc{}, rc{}, nil),
			change(`module.net.aws_vpc.main["east"]`, update_, rc{"cidr": "a"}, rc{"cidr": "b"}, rc{}, rc{}, nil),
		}, nil),
		"sensitive": doc([]rc{change("aws_db_instance.db", create, nil, rc{"name": "db", "password": "DO_NOT_LEAK_REPORT_SECRET"}, rc{}, rc{"password": true}, nil)},
			rc{"output_changes": rc{"pw": rc{"actions": []string{"create"}, "before": nil, "after": "DO_NOT_LEAK_REPORT_SECRET", "after_unknown": false, "after_sensitive": true}}}),
		"nested-objects": doc([]rc{change("aws_instance.web", update_,
			rc{"tags": rc{"env": "dev", "team": "a"}, "ebs": []any{rc{"size": 8}}},
			rc{"tags": rc{"env": "prod", "team": "a"}, "ebs": []any{rc{"size": 16}}}, rc{}, rc{}, nil)}, nil),
		"unsupported-actions": doc([]rc{change("aws_thing.odd", []string{"create", "update"}, nil, rc{"a": 1}, rc{}, rc{}, nil)}, nil),
		"incomplete":          doc([]rc{change("aws_s3_bucket.logs", create, nil, rc{"bucket": "logs"}, rc{}, rc{}, nil)}, rc{"complete": false, "errored": true}),
	}
}

func TestJSONGolden(t *testing.T) {
	for name, raw := range jsonCases() {
		t.Run(name, func(t *testing.T) {
			got := renderJSON(t, raw)
			if !json.Valid([]byte(got)) {
				t.Fatalf("invalid JSON:\n%s", got)
			}
			path := filepath.Join("testdata", name+".golden.json")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("%s differs from golden (run with -update to review):\n%s", name, got)
			}
		})
	}
}

func TestJSONDeterministic(t *testing.T) {
	raw := doc([]rc{
		change("aws_s3_bucket.b", create, nil, rc{"bucket": "b", "tags": rc{"z": 1, "a": 2, "m": 3}}, rc{}, rc{}, nil),
		change("aws_s3_bucket.a", update_, rc{"x": 1}, rc{"x": 2}, rc{}, rc{}, nil),
	}, nil)
	first := renderJSON(t, raw)
	for i := 0; i < 20; i++ {
		if got := renderJSON(t, raw); got != first {
			t.Fatalf("run %d differs", i)
		}
	}
}

// A cut must leave valid JSON, inside the byte budget, with the omissions counted.
func TestJSONCutIsValid(t *testing.T) {
	long := make([]any, 30) // 30 strings of 100 bytes: over the per-value byte cap
	for i := range long {
		long[i] = strings.Repeat("x", 100)
	}
	var cs []rc
	for i := 0; i < 400; i++ {
		after := rc{"attr00": long}
		for j := 1; j < 30; j++ {
			after[fmt.Sprintf("attr%02d", j)] = "v"
		}
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.b%05d", i), create, nil, after, rc{}, rc{}, nil))
	}
	out := renderJSON(t, doc(cs, nil))
	if len(out) > MaxJSONBytes {
		t.Fatalf("%d bytes, budget %d", len(out), MaxJSONBytes)
	}
	var d Doc
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Changes) > MaxResources || d.Truncated.Changes != 400-len(d.Changes) || d.Truncated.Changes == 0 {
		t.Fatalf("changes %d, truncated %+v", len(d.Changes), d.Truncated)
	}
	if d.Truncated.Attributes == 0 || d.Changes[0].AttributesOmitted == 0 {
		t.Fatalf("attribute cap not reported: %+v", d.Truncated)
	}
	if d.Summary.Added != 400 {
		t.Fatalf("summary %+v", d.Summary)
	}
}

// The byte budget, not the row caps, must be what cuts when rows are large.
func TestJSONByteBudgetCuts(t *testing.T) {
	val := strings.Repeat("y", MaxValueRunes)
	var cs []rc
	for i := 0; i < MaxResources; i++ {
		after := rc{}
		for j := 0; j < 3; j++ {
			after[fmt.Sprintf("%s%d", strings.Repeat("k", 280), j)] = val
		}
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.b%03d", i), create, nil, after, rc{}, rc{}, nil))
	}
	out := renderJSON(t, doc(cs, nil))
	var d Doc
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatal(err)
	}
	if len(out) > MaxJSONBytes || len(d.Changes)+d.Truncated.Changes != MaxResources {
		t.Fatalf("%d bytes, %d changes, truncated %+v", len(out), len(d.Changes), d.Truncated)
	}
}

// Consumers that ignore unknown fields keep working when fields are added within v1.
func TestJSONToleratesExtraFields(t *testing.T) {
	out := renderJSON(t, jsonCases()["mixed"])
	var base Doc
	if err := json.Unmarshal([]byte(out), &base); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	m["futureTopLevel"] = rc{"x": 1}
	m["changes"].([]any)[0].(map[string]any)["futureField"] = []int{1}
	raw, _ := json.Marshal(m)
	var ext Doc
	if err := json.Unmarshal(raw, &ext); err != nil {
		t.Fatalf("extra fields broke decoding: %v", err)
	}
	if ext.Schema != SchemaV1 || len(ext.Changes) != len(base.Changes) || ext.Changes[0].Address != base.Changes[0].Address {
		t.Fatal("decoded document differs")
	}
}

func TestJSONNoSecretLeak(t *testing.T) {
	out := renderJSON(t, jsonCases()["sensitive"])
	if strings.Contains(out, "DO_NOT_LEAK") {
		t.Fatalf("secret emitted:\n%s", out)
	}
	var d Doc
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Outputs) != 1 || !d.Outputs[0].Sensitive || d.Outputs[0].After != nil || d.Outputs[0].Before != nil {
		t.Fatalf("output %+v", d.Outputs)
	}
	found := false
	for _, a := range d.Changes[0].Attributes {
		if a.Path == "password" {
			found = true
			if !a.Sensitive || a.After != nil || a.Before != nil {
				t.Fatalf("password row %+v", a)
			}
		}
	}
	if !found {
		t.Fatal("password row missing")
	}
}

func TestJSONUnknownCarriesNoValue(t *testing.T) {
	var d Doc
	if err := json.Unmarshal([]byte(renderJSON(t, jsonCases()["create"])), &d); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range d.Changes[0].Attributes {
		if a.Unknown {
			found = true
			if a.After != nil {
				t.Fatalf("unknown with value: %+v", a)
			}
		}
	}
	if !found {
		t.Fatal("no unknown attribute in fixture")
	}
}

func TestJSONStripsInvisibleCharacters(t *testing.T) {
	bad := string([]rune{0x202a, 0x202e, 0x2066, 0x200b, 0x200d, 0xfeff, 1})
	out := renderJSON(t, doc([]rc{change(`aws_s3_bucket.a`+bad+`b`, update_, rc{"k" + bad: "v" + bad}, rc{"k" + bad: "w" + bad}, rc{}, rc{}, nil)}, nil))
	for _, r := range bad {
		if strings.ContainsRune(out, r) {
			t.Fatalf("output contains U+%04X", r)
		}
	}
}

// A value over the byte cap, or nested too deep, is replaced by null and flagged, never cut mid-way.
func TestJSONValueCap(t *testing.T) {
	big := make([]any, 30)
	for i := range big {
		big[i] = strings.Repeat("x", 100)
	}
	if v, trunc := jvalue(big); v != nil || !trunc {
		t.Fatalf("oversized value kept: %v %v", v, trunc)
	}
	deep := any("x")
	for i := 0; i < maxJSONDepth+2; i++ {
		deep = []any{deep}
	}
	if v, trunc := jvalue(deep); v != nil || !trunc {
		t.Fatalf("deep value kept: %v %v", v, trunc)
	}
	if v, trunc := jvalue(map[string]any{"a": []any{1.0, "b"}}); v == nil || trunc {
		t.Fatalf("small value dropped: %v %v", v, trunc)
	}
}

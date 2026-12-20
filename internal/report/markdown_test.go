package report

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hclaro/internal/extplan"
	"hclaro/internal/plan"
	"hclaro/internal/preflight"
)

var update = flag.Bool("update", false, "rewrite golden files")

type rc map[string]any

// change builds one resource_changes entry.
func change(addr string, actions []string, before, after, unknown, afterSens any, replace [][]any) rc {
	typ, name := "aws_thing", "x"
	if parts := strings.Split(addr, "."); len(parts) >= 2 {
		typ, name = parts[len(parts)-2], parts[len(parts)-1]
	}
	return rc{"address": addr, "mode": "managed", "type": typ, "name": strings.SplitN(name, "[", 2)[0],
		"provider_name": "registry.terraform.io/hashicorp/aws",
		"change": rc{"actions": actions, "before": before, "after": after, "after_unknown": unknown,
			"before_sensitive": false, "after_sensitive": afterSens, "replace_paths": replace}}
}

func doc(changes []rc, extra rc) []byte {
	d := rc{"format_version": "1.2", "terraform_version": "1.9.8", "timestamp": "2026-01-02T03:04:05Z",
		"planned_values": rc{"root_module": rc{}}, "resource_changes": changes}
	for k, v := range extra {
		d[k] = v
	}
	raw, _ := json.Marshal(d)
	return raw
}

func render(t *testing.T, raw []byte) string {
	t.Helper()
	rec, err := extplan.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	rec.Name = "plan.json"
	rec.Opened = time.Unix(0, 0)
	var b bytes.Buffer
	if err := Markdown(&b, rec, impactOf(rec)); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func impactOf(rec *extplan.Record) preflight.Impact {
	return preflight.ImpactOf("plan", nil, rec.Review.Changes, rec.Review.Summary, rec.Review.Imports)
}

func golden(t *testing.T, name string, raw []byte) {
	t.Helper()
	got := render(t, raw)
	path := filepath.Join("testdata", name+".golden.md")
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
}

var (
	create  = []string{"create"}
	update_ = []string{"update"}
	del     = []string{"delete"}
	repl    = []string{"delete", "create"}
)

func TestGolden(t *testing.T) {
	cases := map[string][]byte{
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
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) { golden(t, name, raw) })
	}
}

func TestDeterministic(t *testing.T) {
	raw := doc([]rc{
		change("aws_s3_bucket.b", create, nil, rc{"bucket": "b", "tags": rc{"z": 1, "a": 2, "m": 3}}, rc{}, rc{}, nil),
		change("aws_s3_bucket.a", update_, rc{"x": 1}, rc{"x": 2}, rc{}, rc{}, nil),
	}, nil)
	first := render(t, raw)
	for i := 0; i < 20; i++ {
		if got := render(t, raw); got != first {
			t.Fatalf("run %d differs", i)
		}
	}
}

func TestCaps(t *testing.T) {
	var cs []rc
	for i := 0; i < 5000; i++ {
		after := rc{}
		for j := 0; j < 40; j++ {
			after[fmt.Sprintf("attr%02d", j)] = j
		}
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.b%05d", i), create, nil, after, rc{}, rc{}, nil))
	}
	rec, err := extplan.Parse(doc(cs, nil)) // parsing 5,000 resources is not what is timed
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	start := time.Now()
	if err := Markdown(&buf, rec, impactOf(rec)); err != nil {
		t.Fatal(err)
	}
	// Generous: shared CI runners are several times slower than a laptop (about 0.1s here).
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("rendering took %s", d)
	}
	out := buf.String()
	if n := strings.Count(out, "<details>"); n > MaxResources {
		t.Fatalf("%d details blocks, cap %d", n, MaxResources)
	}
	if rows := strings.Count(out, "| attr"); rows > MaxAttrRows {
		t.Fatalf("%d attribute rows, cap %d", rows, MaxAttrRows)
	}
	for _, want := range []string{"4700 more changes not shown.", "15 more attributes not shown.", "(attributes not shown)", "| 5000 | 0 | 0 | 0 |"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if len(out) > 65536 {
		t.Errorf("report is %d bytes, over the 65,536 comment limit", len(out))
	}
}

func TestInjectionIsEscaped(t *testing.T) {
	evil := "x\n# Heading\n[click](http://evil.test) <script>alert(1)</script> @octocat `tick` | col"
	raw := doc([]rc{change(`aws_s3_bucket.logs["`+evil+`"]`, update_, rc{"k": evil}, rc{"k": evil + "2", evil: "v"}, rc{}, rc{}, nil)},
		rc{"warnings": []string{evil}})
	// Engine warnings are not part of the plan document the parser reads; set one directly as well.
	rec, err := extplan.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	rec.Name = evil
	rec.Review.Warnings = append(rec.Review.Warnings, evil)
	var b bytes.Buffer
	if err := Markdown(&b, rec, impactOf(rec)); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, bad := range []string{"\n# Heading", "[click](", "<script", "@octocat", "http://evil", "](http"} {
		if strings.Contains(out, bad) {
			t.Errorf("output contains %q:\n%s", bad, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "# ") && line != "# Hclaro plan review" {
			t.Errorf("injected heading line %q", line)
		}
	}
}

// Raw sensitive values must never be rendered, and Detail.Before/After are not used.
func TestNoSecretLeak(t *testing.T) {
	out := render(t, doc([]rc{change("aws_db_instance.db", create, nil, rc{"password": "DO_NOT_LEAK_REPORT_SECRET"}, rc{}, rc{"password": true}, nil)},
		rc{"output_changes": rc{"pw": rc{"actions": []string{"create"}, "before": nil, "after": "DO_NOT_LEAK_REPORT_SECRET", "after_unknown": false, "after_sensitive": true}}}))
	if strings.Contains(out, "DO_NOT_LEAK") {
		t.Fatalf("secret rendered:\n%s", out)
	}
	if !strings.Contains(out, "(sensitive)") {
		t.Fatal("missing (sensitive) marker")
	}
}

// Escaping can lengthen text five-fold, so the byte budget (not the row caps) keeps the report
// inside a comment, and cutting must leave every <details> block closed and the footer in place.
func TestByteBudgetWorstCase(t *testing.T) {
	long := strings.Repeat(":", 300) // each ':' escapes to "&#58;"
	var cs []rc
	for i := 0; i < 300; i++ {
		after := rc{}
		for j := 0; j < 25; j++ {
			after[fmt.Sprintf("%s%02d", strings.Repeat("@", 200), j)] = long
		}
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.b%03d", i), create, nil, after, rc{}, rc{}, nil))
	}
	out := render(t, doc(cs, nil))
	if len(out) > MaxBytes+1000 || len(out) > 65536 {
		t.Fatalf("report is %d bytes, budget %d", len(out), MaxBytes)
	}
	if o, c := strings.Count(out, "<details>"), strings.Count(out, "</details>"); o != c || o == 0 {
		t.Fatalf("%d <details> opened, %d closed", o, c)
	}
	if !strings.HasSuffix(out, footer+"\n") || !strings.Contains(out, "more changes not shown") {
		t.Fatalf("footer or cut notice missing:\n%s", out[max(0, len(out)-300):])
	}
}

// A cap that is reached inside one group must stop all groups: no header may be left with no rows.
func TestNoOrphanGroupHeader(t *testing.T) {
	var cs []rc
	for i := 0; i < MaxResources; i++ {
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.d%03d", i), []string{"delete"}, rc{"a": 1}, nil, rc{}, rc{}, nil))
	}
	for i := 0; i < 5; i++ {
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.c%d", i), create, nil, rc{"a": 1}, rc{}, rc{}, nil))
	}
	out := render(t, doc(cs, nil))
	if strings.Contains(out, "### Create") {
		t.Fatalf("Create header printed with no rows under it")
	}
	if !strings.Contains(out, "5 more changes not shown.") {
		t.Fatal("missing cut notice")
	}
}

// Destructive groups come before creates, so a cap never hides a delete behind creates.
func TestDeletesSurviveTheCap(t *testing.T) {
	var cs []rc
	for i := 0; i < MaxResources+5; i++ {
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.c%03d", i), create, nil, rc{"a": 1}, rc{}, rc{}, nil))
	}
	for i := 0; i < 5; i++ {
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.d%d", i), []string{"delete"}, rc{"a": 1}, nil, rc{}, rc{}, nil))
	}
	out := render(t, doc(cs, nil))
	for i := 0; i < 5; i++ {
		if !strings.Contains(out, fmt.Sprintf("aws_s3_bucket.d%d", i)) {
			t.Fatalf("delete %d hidden by the cap", i)
		}
	}
	if strings.Index(out, "### Delete") > strings.Index(out, "### Create") {
		t.Fatal("Delete group must come before Create")
	}
}

func TestTruncatedNoteWithoutAttributes(t *testing.T) {
	var b strings.Builder
	rows := 0
	resource(&b, plan.Change{Address: "aws_s3_bucket.b"}, plan.Detail{Truncated: true}, &rows)
	if !strings.Contains(b.String(), "truncated") {
		t.Fatalf("no truncation note: %q", b.String())
	}
}

func TestInvisibleCharactersAreStripped(t *testing.T) {
	bad := "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u200b\u200d\u200f\ufeff"
	out := render(t, doc([]rc{change(`aws_s3_bucket.a`+bad+`b`, update_, rc{"k" + bad: "v" + bad}, rc{"k" + bad: "w" + bad}, rc{}, rc{}, nil)}, nil))
	for _, r := range bad {
		if strings.ContainsRune(out, r) {
			t.Fatalf("output contains U+%04X", r)
		}
	}
}

// The "forced by" text must come from the change the row is about, not another change at the
// same address.
func TestForcingMatchesRowAction(t *testing.T) {
	rec := &extplan.Record{Version: "1.9.8"}
	rec.Review = plan.Review{
		Summary: map[string]int{},
		Changes: []plan.Change{{ID: "1", Address: "a.b", Action: plan.Update}, {ID: "2", Address: "a.b", Action: plan.Replace}},
		Details: map[string]plan.Detail{
			"1": {Attributes: []plan.AttributeChange{{Path: "wrongpath", ForcesReplacement: true}}},
			"2": {Attributes: []plan.AttributeChange{{Path: "rightpath", ForcesReplacement: true}}},
		},
	}
	imp := preflight.Impact{HighRisk: []preflight.Resource{{Address: "a.b", Action: plan.Replace}}}
	var b bytes.Buffer
	if err := Markdown(&b, rec, imp); err != nil {
		t.Fatal(err)
	}
	var line string
	for _, l := range strings.Split(b.String(), "\n") {
		if strings.Contains(l, "**replace**") {
			line = l
		}
	}
	if !strings.Contains(line, "rightpath") || strings.Contains(line, "wrongpath") {
		t.Fatalf("attention line %q", line)
	}
}

// Bare "www." and "scheme://" text must not survive in values, where GitHub would autolink it.
func TestNoAutolinkText(t *testing.T) {
	v := "see www.evil.example or https://evil.example/x"
	out := render(t, doc([]rc{change("aws_s3_bucket.a", update_, rc{"k": v}, rc{"k": v + "2"}, rc{}, rc{}, nil)}, nil))
	for _, bad := range []string{"www.", "://"} {
		if strings.Contains(out, bad) {
			t.Fatalf("output contains %q:\n%s", bad, out)
		}
	}
}

// Every supported action has its own marker, group title and status contribution.
func TestEveryActionIsDistinguished(t *testing.T) {
	imp := change("aws_s3_bucket.imp", []string{"no-op"}, rc{"b": 1}, rc{"b": 1}, rc{}, rc{}, nil)
	imp["change"].(rc)["importing"] = rc{"id": "bucket-1"}
	data := change("data.aws_ami.d", []string{"read"}, nil, rc{"id": "ami"}, rc{}, rc{}, nil)
	data["mode"] = "data"
	out := render(t, doc([]rc{
		change("aws_a.create", create, nil, rc{"a": 1}, rc{}, rc{}, nil),
		change("aws_a.update", update_, rc{"a": 1}, rc{"a": 2}, rc{}, rc{}, nil),
		change("aws_a.delete", del, rc{"a": 1}, nil, rc{}, rc{}, nil),
		change("aws_a.replace", repl, rc{"a": 1}, rc{"a": 2}, rc{}, rc{}, [][]any{{"a"}}),
		change("aws_a.replace2", []string{"create", "delete"}, rc{"a": 1}, rc{"a": 2}, rc{}, rc{}, [][]any{{"a"}}),
		change("aws_a.forget", []string{"forget"}, rc{"a": 1}, nil, rc{}, rc{}, nil),
		change("aws_a.odd", []string{"create", "update"}, nil, rc{"a": 1}, rc{}, rc{}, nil),
		imp, data,
	}, nil))
	for _, want := range []string{
		"**🔴 Review required** · 5 resource(s) destroyed, replaced, forgotten or unsupported",
		"### 🔴 Delete (1)", "### 🟠 Replace (2)", "### 🟣 Unsupported action (1)", "### 🟡 Forget (stop managing) (1)",
		"### 🟡 Update (1)", "### 📥 Import (1)", "### 🟢 Create (1)", "### 🔵 Read (1)",
		"🟡 Forget (stop managing, kept in the cloud): 1", "📥 Import: 1", "aws_s3_bucket.imp (📥 import)",
		"> [!CAUTION]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestStatusLine(t *testing.T) {
	for name, c := range map[string]struct {
		raw  []byte
		want string
	}{
		"none":       {doc(nil, nil), "**🟢 No changes**"},
		"safe":       {doc([]rc{change("aws_a.c", create, nil, rc{"a": 1}, rc{}, rc{}, nil)}, nil), "**🟢 No destructive changes**"},
		"incomplete": {doc([]rc{change("aws_a.d", del, rc{"a": 1}, nil, rc{}, rc{}, nil)}, rc{"complete": false, "errored": true}), "**⚠️ Incomplete plan**"},
	} {
		if out := render(t, c.raw); !strings.Contains(out, c.want) || (name == "incomplete" && strings.Contains(out, "Review required")) {
			t.Errorf("%s: want %q in:\n%s", name, c.want, out)
		}
	}
}

package report

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"hclaro/internal/extplan"
	"hclaro/internal/plan"
	"hclaro/internal/preflight"
)

func renderHTML(t *testing.T, raw []byte) string {
	t.Helper()
	rec, err := extplan.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	rec.Name = "plan.json"
	rec.Opened = time.Unix(0, 0)
	var b bytes.Buffer
	if err := HTML(&b, rec, impactOf(rec)); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

var tagRe = regexp.MustCompile(`<(/?)([a-zA-Z][a-zA-Z0-9]*)[^>]*>`)

// balanced fails unless every non-void tag is closed in order.
func balanced(t *testing.T, out string) {
	t.Helper()
	void := map[string]bool{"meta": true, "br": true, "hr": true, "img": true, "link": true, "input": true}
	var stack []string
	for _, m := range tagRe.FindAllStringSubmatch(out, -1) {
		name := strings.ToLower(m[2])
		switch {
		case void[name]:
		case m[1] == "":
			stack = append(stack, name)
		case len(stack) == 0 || stack[len(stack)-1] != name:
			t.Fatalf("unbalanced </%s>, stack %v", name, stack)
		default:
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) != 0 {
		t.Fatalf("unclosed tags %v", stack)
	}
}

// noExternal checks the document pulls in nothing and runs nothing.
func noExternal(t *testing.T, out string) {
	t.Helper()
	// Plan text may itself hold a URL (an output value); it is escaped, inert text. What must
	// never exist is markup that fetches or links anything.
	for _, bad := range []string{"<script", "<link", "@import", "url(", "<img", "<iframe", "<a ", "<form", "<base", "<meta http-equiv", "src=", "href=", "action=", "srcset="} {
		if strings.Contains(out, bad) {
			t.Errorf("output contains %q", bad)
		}
	}
}

func TestHTMLGolden(t *testing.T) {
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
		t.Run(name, func(t *testing.T) {
			got := renderHTML(t, raw)
			noExternal(t, got)
			balanced(t, got)
			path := filepath.Join("testdata", name+".golden.html")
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

func TestHTMLDeterministic(t *testing.T) {
	raw := doc([]rc{
		change("aws_s3_bucket.b", create, nil, rc{"bucket": "b", "tags": rc{"z": 1, "a": 2, "m": 3}}, rc{}, rc{}, nil),
		change("aws_s3_bucket.a", update_, rc{"x": 1}, rc{"x": 2}, rc{}, rc{}, nil),
	}, nil)
	first := renderHTML(t, raw)
	for i := 0; i < 20; i++ {
		if renderHTML(t, raw) != first {
			t.Fatalf("run %d differs", i)
		}
	}
}

func TestHTMLInjectionIsEscaped(t *testing.T) {
	evil := `"><script>alert(1)</script><img src=x onerror=alert(2)> javascript:alert(3) ' onclick='x`
	raw := doc([]rc{change(`aws_s3_bucket.logs["`+evil+`"]`, repl, rc{"k": evil}, rc{"k": evil + "2", evil: "v"}, rc{}, rc{}, [][]any{{"k"}})}, nil)
	rec, err := extplan.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	rec.Name = evil
	rec.Review.Warnings = append(rec.Review.Warnings, evil)
	var b bytes.Buffer
	if err := HTML(&b, rec, impactOf(rec)); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, bad := range []string{"<script", "<img", "onerror=alert(2)>", "' onclick='"} {
		if strings.Contains(out, bad) {
			t.Errorf("output contains raw %q", bad)
		}
	}
	if !strings.Contains(out, "&lt;script&gt;") || !strings.Contains(out, "javascript:alert(3)") {
		t.Error("expected escaped markup and inert javascript: text")
	}
	balanced(t, out)
}

func TestHTMLNoSecretLeak(t *testing.T) {
	out := renderHTML(t, doc([]rc{change("aws_db_instance.db", create, nil, rc{"password": "DO_NOT_LEAK_REPORT_SECRET"}, rc{}, rc{"password": true}, nil)},
		rc{"output_changes": rc{"pw": rc{"actions": []string{"create"}, "before": nil, "after": "DO_NOT_LEAK_REPORT_SECRET", "after_unknown": false, "after_sensitive": true}}}))
	if strings.Contains(out, "DO_NOT_LEAK") {
		t.Fatalf("secret rendered:\n%s", out)
	}
	if !strings.Contains(out, "(sensitive)") {
		t.Fatal("missing (sensitive) marker")
	}
}

func TestHTMLInvisibleCharactersAreStripped(t *testing.T) {
	bad := "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u200b\u200d\u200f\ufeff"
	out := renderHTML(t, doc([]rc{change(`aws_s3_bucket.a`+bad+`b`, update_, rc{"k" + bad: "v" + bad}, rc{"k" + bad: "w" + bad}, rc{}, rc{}, nil)}, nil))
	for _, r := range bad {
		if strings.ContainsRune(out, r) {
			t.Fatalf("output contains U+%04X", r)
		}
	}
}

func TestHTMLForcingMatchesRowAction(t *testing.T) {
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
	if err := HTML(&b, rec, imp); err != nil {
		t.Fatal(err)
	}
	var line string
	for _, l := range strings.Split(b.String(), "\n") {
		if strings.Contains(l, "replacement forced by") {
			line = l
		}
	}
	if !strings.Contains(line, "rightpath") || strings.Contains(line, "wrongpath") {
		t.Fatalf("attention line %q", line)
	}
}

// Escaping lengthens text, so the byte budget (not the row caps) bounds the report; a cut must
// leave well-formed HTML with a count of what was dropped.
func TestHTMLByteBudgetWorstCase(t *testing.T) {
	// The row caps keep real plans far below MaxHTMLBytes, so shrink the budget to reach the cut.
	old := htmlBudget
	htmlBudget = htmlReserveBytes + 20000
	defer func() { htmlBudget = old }()
	long := strings.Repeat("'", 100) // each quote escapes to "&#39;"
	var cs []rc
	for i := 0; i < 100; i++ {
		after := rc{}
		for j := 0; j < 25; j++ {
			after[fmt.Sprintf("attr%02d", j)] = long
		}
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.b%03d", i), create, nil, after, rc{}, rc{}, nil))
	}
	out := renderHTML(t, doc(cs, nil))
	if len(out) > htmlBudget {
		t.Fatalf("report is %d bytes, budget %d", len(out), htmlBudget)
	}
	balanced(t, out)
	if !strings.Contains(out, "more changes not shown.") || !strings.Contains(out, "Generated by hclaro.") {
		t.Fatalf("cut notice or footer missing:\n%s", out[max(0, len(out)-400):])
	}
}

func TestHTMLNoOrphanGroupHeader(t *testing.T) {
	var cs []rc
	for i := 0; i < MaxResources; i++ {
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.d%03d", i), []string{"delete"}, rc{"a": 1}, nil, rc{}, rc{}, nil))
	}
	for i := 0; i < 5; i++ {
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.c%d", i), create, nil, rc{"a": 1}, rc{}, rc{}, nil))
	}
	out := renderHTML(t, doc(cs, nil))
	if strings.Contains(out, "Create (") {
		t.Fatal("Create header printed with no rows under it")
	}
	if !strings.Contains(out, "5 more changes not shown.") {
		t.Fatal("missing cut notice")
	}
	if strings.Index(out, "Delete (") < 0 {
		t.Fatal("Delete group missing")
	}
}

func TestHTMLCaps(t *testing.T) {
	var cs []rc
	for i := 0; i < 2000; i++ {
		after := rc{}
		for j := 0; j < 40; j++ {
			after[fmt.Sprintf("attr%02d", j)] = j
		}
		cs = append(cs, change(fmt.Sprintf("aws_s3_bucket.b%05d", i), create, nil, after, rc{}, rc{}, nil))
	}
	out := renderHTML(t, doc(cs, nil))
	if n := strings.Count(out, "<details"); n > MaxResources {
		t.Fatalf("%d details blocks, cap %d", n, MaxResources)
	}
	for _, want := range []string{"1700 more changes not shown.", "15 more attributes not shown.", "(attributes not shown)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	balanced(t, out)
}

func TestHTMLBrandVerdictAndImport(t *testing.T) {
	imp := change("aws_s3_bucket.imp", []string{"no-op"}, rc{"b": 1}, rc{"b": 1}, rc{}, rc{}, nil)
	imp["change"].(rc)["importing"] = rc{"id": "bucket-1"}
	out := renderHTML(t, doc([]rc{change("aws_a.d", del, rc{"a": 1}, nil, rc{}, rc{}, nil), imp}, nil))
	for _, want := range []string{
		`aria-label="Hclaro"`, "--brand-lime:#C5F04A", `class="verdict review"`, "Review required",
		`<span class="badge import">↓ import</span>`, "aws_s3_bucket.imp (import)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	balanced(t, out)
	noExternal(t, out)
	for name, c := range map[string]struct {
		raw  []byte
		want string
	}{
		"none":       {doc(nil, nil), `verdict ok`},
		"incomplete": {doc([]rc{change("aws_a.c", create, nil, rc{"a": 1}, rc{}, rc{}, nil)}, rc{"complete": false, "errored": true}), `verdict incomplete`},
	} {
		if !strings.Contains(renderHTML(t, c.raw), c.want) {
			t.Errorf("%s: missing %q", name, c.want)
		}
	}
}

package report

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"testing"
	"time"

	"hclaro/fixtures"
	"hclaro/internal/extplan"
)

const (
	cNested = "CANARY_NESTED_MAP_7f3a"
	cList   = "CANARY_LIST_7f3a"
	cObj    = "CANARY_OBJECT_7f3a"
	cMod    = "CANARY_MODULE_7f3a"
	cOut    = "CANARY_OUTPUT_7f3a"
	cUnflag = "CANARY_UNFLAGGED_7f3a"
	cBefore = "CANARY_BEFORE_7f3a"
)

var canaries = []string{cNested, cList, cObj, cMod, cOut, cUnflag, cBefore, fixtures.Canary}

// canaryPlans cover sensitive values in maps, lists, objects, child modules and outputs, plus
// secret-looking values the engine did not flag (a missing flag is no proof of safety).
func canaryPlans() map[string][]byte {
	return map[string][]byte{
		"nested": doc([]rc{change("aws_db_instance.db", update_,
			rc{"name": "db", "creds": rc{"inner": rc{"token": cBefore}}},
			rc{"name": "db", "creds": rc{"inner": rc{"token": cNested}}, "list": []any{rc{"pw": cList}, "x"}, "obj": rc{"k": cObj}},
			rc{}, rc{"creds": rc{"inner": rc{"token": true}}, "list": []any{rc{"pw": true}, false}, "obj": true}, nil)}, nil),
		"module": doc([]rc{change("module.a.module.b.aws_db_instance.db[0]", create, nil,
			rc{"name": "db", "password": cMod}, rc{}, rc{"password": true}, nil)}, nil),
		"outputs": doc(nil, rc{"output_changes": rc{
			"flagged": rc{"actions": []string{"create"}, "before": nil, "after": cOut, "after_unknown": false, "after_sensitive": true},
			"mapped":  rc{"actions": []string{"update"}, "before": rc{"a": cBefore}, "after": rc{"a": cOut}, "after_unknown": false, "before_sensitive": true, "after_sensitive": true},
		}}),
		"unflagged": doc([]rc{change("aws_iam_access_key.k", create, nil,
			rc{"secret_access_key": cUnflag, "password": cUnflag, "api_token": cUnflag}, rc{}, rc{}, nil)}, nil),
		"all-actions": fixtures.PlanAllActions,
	}
}

func renderAll(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	rec, err := extplan.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	rec.Name, rec.Opened = "plan.json", time.Unix(0, 0)
	out := map[string]string{}
	for name, f := range map[string]func(*bytes.Buffer) error{
		"markdown": func(b *bytes.Buffer) error { return Markdown(b, rec, impactOf(rec)) },
		"json":     func(b *bytes.Buffer) error { return JSON(b, rec, impactOf(rec)) },
		"html":     func(b *bytes.Buffer) error { return HTML(b, rec, impactOf(rec)) },
	} {
		var b bytes.Buffer
		if err := f(&b); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = b.String()
	}
	return out
}

func TestRedactionCanaries(t *testing.T) {
	for plan, raw := range canaryPlans() {
		for format, text := range renderAll(t, raw) {
			t.Run(plan+"/"+format, func(t *testing.T) {
				for _, c := range canaries {
					if strings.Contains(text, c) {
						t.Fatalf("canary %q rendered:\n%s", c, text)
					}
				}
			})
		}
	}
}

// Detail.Before/After are the unredacted-by-shape values; no renderer may read them. AttributeChange and
// Output values are already redacted and stay allowed.
// shortcut: name-based, not type-checked; upgrade to go/types if a renderer renames these vars.
func TestRenderersDoNotReadDetailBeforeAfter(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "Before" && sel.Sel.Name != "After") {
					return true
				}
				switch x := sel.X.(type) {
				case *ast.Ident: // d / det are the Detail parameters of the renderers
					if x.Name == "d" || x.Name == "det" {
						t.Errorf("%s: Detail.%s read", fset.Position(sel.Pos()), sel.Sel.Name)
					}
				case *ast.IndexExpr: // r.Details[id].Before
					t.Errorf("%s: indexed .%s read", fset.Position(sel.Pos()), sel.Sel.Name)
				}
				return true
			})
		}
	}
}

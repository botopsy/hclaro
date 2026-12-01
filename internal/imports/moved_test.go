package imports

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func movedReq(pairs ...string) MovedRequest {
	r := MovedRequest{}
	for i := 0; i+1 < len(pairs); i += 2 {
		r.Pairs = append(r.Pairs, MovedPair{pairs[i], pairs[i+1]})
	}
	return r
}

func movedCodes(p MovedPreview) []string {
	var out []string
	for _, i := range p.Issues {
		out = append(out, i.Code)
	}
	return out
}

func TestMovedBlockQuoting(t *testing.T) {
	from, _ := ParseAddress("aws_s3_bucket.logs")
	to, _ := ParseAddress(`module.m["eu"].aws_s3_bucket.logs[0]`)
	if got, want := MovedBlock(from, to), "moved {\n  from = aws_s3_bucket.logs\n  to   = module.m[\"eu\"].aws_s3_bucket.logs[0]\n}\n"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCheckMovedRoot(t *testing.T) {
	root := project(t, map[string]string{"main.tf": "resource \"aws_s3_bucket\" \"app_logs\" {}\n"})
	env := Env{Root: root, DataDir: filepath.Join(root, ".terraform")}
	p := CheckMoved(env, movedReq("aws_s3_bucket.logs", "aws_s3_bucket.app_logs", "aws_s3_bucket.x", "aws_s3_bucket.x[0]"))
	if p.Blocked || p.Dir != "." || !strings.HasPrefix(p.File, "hclaro_moved_") {
		t.Fatalf("%+v", p)
	}
	for _, want := range []string{"from = aws_s3_bucket.logs\n  to   = aws_s3_bucket.app_logs", "from = aws_s3_bucket.x\n  to   = aws_s3_bucket.x[0]"} {
		if !strings.Contains(p.Content, want) {
			t.Fatalf("missing %q in\n%s", want, p.Content)
		}
	}
	if p.SHA256 != Digest(p.File, "", p.Content) {
		t.Fatal("digest does not cover the file and content")
	}
	if err := WriteNew(root, p.File, []byte(p.Content)); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(root, p.File))
	if string(got) != p.Content {
		t.Fatal("written bytes differ from the preview")
	}
	// The same request now collides with the written file and its blocks.
	again := CheckMoved(env, movedReq("aws_s3_bucket.logs", "aws_s3_bucket.app_logs"))
	if !again.Blocked || !strings.Contains(strings.Join(movedCodes(again), ","), "moved_exists") {
		t.Fatalf("%v", movedCodes(again))
	}
}

func TestCheckMovedRefusals(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		req   MovedRequest
		env   func(*Env)
		code  string
	}{
		{"bad address", nil, movedReq("data.x.y", "aws_s3_bucket.b"), nil, "invalid_address"},
		{"type change", nil, movedReq("aws_s3_bucket.a", "aws_sqs_queue.a"), nil, "invalid_pair"},
		{"same address", nil, movedReq("aws_s3_bucket.a", "aws_s3_bucket.a"), nil, "invalid_pair"},
		{"none", nil, MovedRequest{}, nil, "invalid_pairs"},
		{"from still declared", map[string]string{"main.tf": "resource \"aws_s3_bucket\" \"a\" {}\nresource \"aws_s3_bucket\" \"b\" {}\n"}, movedReq("aws_s3_bucket.a", "aws_s3_bucket.b"), nil, "from_in_config"},
		{"existing moved from (hcl)", map[string]string{"m.tf": "moved {\n  from = aws_s3_bucket.a\n  to = aws_s3_bucket.z\n}\n"}, movedReq("aws_s3_bucket.a", "aws_s3_bucket.b"), nil, "moved_exists"},
		{"existing moved to (json)", map[string]string{"m.tf.json": `{"moved":[{"from":"aws_s3_bucket.q","to":"aws_s3_bucket.b"}]}`}, movedReq("aws_s3_bucket.a", "aws_s3_bucket.b"), nil, "moved_exists"},
		{"undecodable json", map[string]string{"bad.tf.json": `{`}, movedReq("aws_s3_bucket.a", "aws_s3_bucket.b"), nil, "config_unreadable"},
		{"git ignores", nil, movedReq("aws_s3_bucket.a", "aws_s3_bucket.b"), func(e *Env) { e.Ignored = func(string) (bool, error) { return true, nil } }, "folder_ignored"},
		{"git cannot tell", nil, movedReq("aws_s3_bucket.a", "aws_s3_bucket.b"), func(e *Env) { e.Ignored = func(string) (bool, error) { return false, errors.New("x") } }, "folder_ignored"},
		{"module not found", nil, movedReq("aws_s3_bucket.a", "module.m.aws_s3_bucket.a", "module.m.aws_s3_bucket.c", "module.m.aws_s3_bucket.d"), nil, "mixed_modules"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := project(t, c.files)
			env := Env{Root: root, DataDir: filepath.Join(root, ".terraform")}
			if c.env != nil {
				c.env(&env)
			}
			p := CheckMoved(env, c.req)
			if !p.Blocked || !strings.Contains(strings.Join(movedCodes(p), ","), c.code) {
				t.Fatalf("want %s got %v", c.code, movedCodes(p))
			}
		})
	}
}

func TestCheckMovedExistingFileAndModuleFolder(t *testing.T) {
	root := project(t, map[string]string{"main.tf": "module \"m\" {}\n"})
	env := Env{Root: root, DataDir: filepath.Join(root, ".terraform")}
	p := CheckMoved(env, movedReq("aws_s3_bucket.a", "module.m.aws_s3_bucket.a"))
	if p.Blocked || p.Dir != "." || !strings.Contains(p.Content, "to   = module.m.aws_s3_bucket.a") {
		t.Fatalf("moving into a module is written in the calling module: %+v", p)
	}
	if err := os.WriteFile(filepath.Join(root, p.File), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := CheckMoved(env, movedReq("aws_s3_bucket.a", "module.m.aws_s3_bucket.a")); !got.Blocked || !strings.Contains(strings.Join(movedCodes(got), ","), "file_exists") {
		t.Fatalf("%v", movedCodes(got))
	}
	// A rename inside a module needs the module's folder; without a manifest it is refused.
	if got := CheckMoved(env, movedReq("module.m.aws_s3_bucket.a", "module.m.aws_s3_bucket.b")); !got.Blocked || movedCodes(got)[0] != "folder_unresolved" {
		t.Fatalf("%v", movedCodes(got))
	}
}

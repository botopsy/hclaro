package imports

import (
	"path/filepath"
	"strings"
	"testing"

	"hclaro/internal/state"
)

func removedEnv(root string, addrs ...string) Env {
	env := Env{Root: root, DataDir: filepath.Join(root, ".terraform"), Snapshot: "ready", SupportsRemoved: true}
	for _, a := range addrs {
		env.Index.Resources = append(env.Index.Resources, state.Resource{Address: a, Mode: "managed"})
	}
	return env
}

func removedCodes(p RemovedPreview) string {
	var out []string
	for _, i := range p.Issues {
		out = append(out, i.Code)
	}
	return strings.Join(out, ",")
}

func TestRemovedBlockDropsKeysAndIsAlwaysDestroyFalse(t *testing.T) {
	for in, from := range map[string]string{
		"aws_s3_bucket.legacy":                   "aws_s3_bucket.legacy",
		"aws_instance.web[2]":                    "aws_instance.web",
		`aws_instance.web["a"]`:                  "aws_instance.web",
		`module.net["eu"].aws_subnet.private[0]`: "module.net.aws_subnet.private",
	} {
		a, err := ParseAddress(in)
		if err != nil {
			t.Fatal(err)
		}
		want := "removed {\n  from = " + from + "\n\n  lifecycle {\n    destroy = false\n  }\n}\n"
		if got := RemovedBlock(a); got != want {
			t.Fatalf("%s:\n%s", in, got)
		}
	}
	m, err := parseRemovedTarget("module.net.module.db")
	if err != nil || !strings.Contains(RemovedBlock(m), "from = module.net.module.db\n") {
		t.Fatalf("%v %v", m, err)
	}
	for _, bad := range []string{"data.aws_ami.x", "module.net[0]", "module.", "../x", `module.a["x"]`} {
		if _, err := parseRemovedTarget(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestCheckRemovedRefusedUntilDeclarationIsGone(t *testing.T) {
	root := project(t, map[string]string{"main.tf": "resource \"aws_s3_bucket\" \"legacy\" {}\n\nmodule \"net\" {}\n"})
	env := removedEnv(root, "aws_s3_bucket.legacy", "module.net.aws_subnet.a")
	p := CheckRemoved(env, RemovedRequest{Addresses: []string{"aws_s3_bucket.legacy"}})
	if !p.Blocked || removedCodes(p) != "from_in_config" || !strings.Contains(p.Issues[0].Message, "main.tf (line 1)") {
		t.Fatalf("%+v", p.Issues)
	}
	if q := CheckRemoved(env, RemovedRequest{Addresses: []string{"module.net"}}); removedCodes(q) != "from_in_config" || !strings.Contains(q.Issues[0].Message, "main.tf") {
		t.Fatalf("module call still declared: %+v", q.Issues)
	}
	// Once the user deletes the declarations the same request passes and writes exactly the preview.
	root = project(t, map[string]string{"main.tf": "# gone\n"})
	env = removedEnv(root, "aws_s3_bucket.legacy", "module.net.aws_subnet.a")
	p = CheckRemoved(env, RemovedRequest{Addresses: []string{"aws_s3_bucket.legacy", "module.net"}})
	if p.Blocked || p.Dir != "." || !strings.HasPrefix(p.File, "hclaro_removed_") || p.NeedsAck {
		t.Fatalf("%+v", p)
	}
	for _, want := range []string{"from = aws_s3_bucket.legacy\n\n  lifecycle {\n    destroy = false\n  }", "from = module.net\n"} {
		if !strings.Contains(p.Content, want) {
			t.Fatalf("missing %q in\n%s", want, p.Content)
		}
	}
	if strings.Contains(p.Content, "destroy = true") || p.SHA256 != Digest(p.File, "", p.Content) {
		t.Fatal("content or digest")
	}
}

func TestCheckRemovedCountNeedsAcknowledgement(t *testing.T) {
	root := project(t, map[string]string{"main.tf": "# gone\n"})
	env := removedEnv(root, "aws_instance.web[0]", "aws_instance.web[1]", "aws_instance.web[2]")
	req := RemovedRequest{Addresses: []string{"aws_instance.web[1]"}}
	p := CheckRemoved(env, req)
	if !p.NeedsAck || !p.Blocked || removedCodes(p) != "instances_unacknowledged" || p.Targets[0].Instances != 3 || p.Targets[0].From != "aws_instance.web" {
		t.Fatalf("%+v", p)
	}
	if !strings.Contains(p.Content, "from = aws_instance.web\n") || strings.Contains(p.Content, "[1]") {
		t.Fatalf("block must cover the resource, not an instance:\n%s", p.Content)
	}
	req.AcknowledgeInstances = true
	if p = CheckRemoved(env, req); p.Blocked || !p.NeedsAck {
		t.Fatalf("%+v", p.Issues)
	}
	// Selecting every instance needs no acknowledgement.
	if p = CheckRemoved(env, RemovedRequest{Addresses: []string{"aws_instance.web[0]", "aws_instance.web[1]", "aws_instance.web[2]"}}); p.Blocked || p.NeedsAck || p.Targets[0].Selected != 3 {
		t.Fatalf("%+v", p)
	}
}

func TestCheckRemovedPreconditions(t *testing.T) {
	root := project(t, map[string]string{
		"main.tf":       "# gone\n",
		"other.tf":      "moved {\n  from = aws_s3_bucket.a\n  to   = aws_s3_bucket.b\n}\n",
		"other.tf.json": `{"removed":[{"from":"aws_s3_bucket.c","lifecycle":{"destroy":false}}]}`,
	})
	env := removedEnv(root, "aws_s3_bucket.a", "aws_s3_bucket.c", "aws_s3_bucket.d")
	for _, addr := range []string{"aws_s3_bucket.a", "aws_s3_bucket.c"} {
		if p := CheckRemoved(env, RemovedRequest{Addresses: []string{addr}}); removedCodes(p) != "block_exists" {
			t.Fatalf("%s: %s", addr, removedCodes(p))
		}
	}
	if p := CheckRemoved(env, RemovedRequest{Addresses: []string{"aws_s3_bucket.zzz"}}); removedCodes(p) != "not_in_state" {
		t.Fatal(removedCodes(p))
	}
	old := env
	old.SupportsRemoved = false
	if p := CheckRemoved(old, RemovedRequest{Addresses: []string{"aws_s3_bucket.d"}}); !p.Blocked || !strings.Contains(p.Issues[0].Message, "Terraform 1.7 or OpenTofu 1.7") {
		t.Fatalf("%+v", p.Issues)
	}
	env.Snapshot = "error"
	if p := CheckRemoved(env, RemovedRequest{Addresses: []string{"aws_s3_bucket.d"}}); removedCodes(p) != "state_unverified" {
		t.Fatal(removedCodes(p))
	}
	env.Snapshot = "ready"
	env.Ignored = func(string) (bool, error) { return true, nil }
	if p := CheckRemoved(env, RemovedRequest{Addresses: []string{"aws_s3_bucket.d"}}); removedCodes(p) != "folder_ignored" {
		t.Fatal(removedCodes(p))
	}
	env.Ignored = nil
	p := CheckRemoved(env, RemovedRequest{Addresses: []string{"aws_s3_bucket.d"}})
	if p.Blocked {
		t.Fatalf("%+v", p.Issues)
	}
	if err := WriteNew(root, p.File, []byte(p.Content)); err != nil {
		t.Fatal(err)
	}
	if again := CheckRemoved(env, RemovedRequest{Addresses: []string{"aws_s3_bucket.d"}}); !strings.Contains(removedCodes(again), "file_exists") {
		t.Fatal(removedCodes(again))
	}
	for _, bad := range [][]string{nil, {"data.aws_ami.x"}, {"x"}, {"../y"}} {
		if p := CheckRemoved(env, RemovedRequest{Addresses: bad}); !p.Blocked || p.Content != "" && len(bad) > 0 && bad[0] != "" {
			t.Fatalf("%v: %+v", bad, p)
		}
	}
}

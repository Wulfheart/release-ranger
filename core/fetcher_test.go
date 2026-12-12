package core

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitReleaser(t *testing.T) {
	dir := t.TempDir()
	remote := filepath.Join(dir, "origin.git")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "empty"))
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.org")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.org")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	g := GitReleaser{}
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	if _, err := g.Retrieve(); err == nil {
		t.Fatal("expected error outside a repository")
	}
	git("--git-dir="+remote, "init", "--bare")
	git("init")
	git("commit", "--allow-empty", "-m", "Initial commit")
	git("remote", "add", "origin", remote)
	check := func(want ...string) {
		t.Helper()
		got, err := g.Retrieve()
		if err != nil || len(got) != len(want) {
			t.Fatalf("Retrieve() = %v, %v, want %v", got, err, want)
		}
		for i, v := range got {
			if v.String() != want[i] {
				t.Fatalf("tag %d = %s, want %s", i, v, want[i])
			}
		}
	}
	check("v0.0.0")
	git("tag", "v1.2.0")
	v := mustVersion(t, "v1.10.0")
	if err := g.Create(v); err != nil {
		t.Fatal(err)
	}
	if got := git("--git-dir="+remote, "cat-file", "-t", v.String()); got != "tag" {
		t.Fatalf("expected annotated remote tag, got %s", got)
	}
	if err := g.Create(v); err == nil {
		t.Fatal("duplicate tag succeeded")
	}
	git("tag", "-d", v.String())
	if err := g.fetch(); err != nil {
		t.Fatal(err)
	}
	check("v1.10.0", "v1.2.0")
	git("tag", "invalid")
	if _, err := g.Retrieve(); err == nil {
		t.Fatal("invalid tag accepted")
	}
}

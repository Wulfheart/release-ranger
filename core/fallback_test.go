//go:build parserfailure

package core

import (
	"os/exec"
	"testing"

	"github.com/Masterminds/semver"
)

func TestBaselineParserFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_DIR", dir)
	if out, err := exec.Command("git", "init", "--bare", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	versions, err := (GitReleaser{}).Retrieve()
	if versions != nil || err != semver.ErrFallback {
		t.Fatalf("Retrieve() = %v, %v, want the injected parser error", versions, err)
	}
}

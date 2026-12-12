package cmd

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/wulfheart/release-ranger/core"
)

type testReleaser struct {
	versions               core.SortedVersionCollection
	retrieveErr, createErr error
	created                []string
}

func (r *testReleaser) Retrieve() (core.SortedVersionCollection, error) {
	return r.versions, r.retrieveErr
}

func (r *testReleaser) Create(v *core.Version) error {
	r.created = append(r.created, v.String())
	return r.createErr
}

func runCommand(t *testing.T, r *testReleaser, args ...string) string {
	t.Helper()
	original, stdout := releaser, os.Stdout
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		os.Stdout = stdout
		out.Close()
		releaser = original
		dryRun, patchRC = false, false
		rootCmd.SetArgs(nil)
	}()
	os.Stdout = out
	releaser = r
	rootCmd.SetArgs(args)
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCommands(t *testing.T) {
	// An empty Git repository supplies the real v0.0.0 baseline.
	t.Setenv("GIT_DIR", t.TempDir())
	initRepo := exec.Command("git", "init", "--bare", os.Getenv("GIT_DIR"))
	if out, err := initRepo.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	versions, err := (core.GitReleaser{}).Retrieve()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ args, want string }{
		{"major", "v1.0.0"}, {"minor", "v0.1.0"}, {"patch", "v0.0.1"}, {"patch --rc", "v0.0.1-rc.0"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			r := &testReleaser{versions: versions}
			args := strings.Fields(tc.args)
			out := runCommand(t, r, append(args, "--dry-run")...)
			if len(r.created) != 0 || !strings.Contains(out, tc.want) {
				t.Fatalf("preview = %q, created %v", out, r.created)
			}
			runCommand(t, r, args...)
			if len(r.created) != 1 || r.created[0] != tc.want {
				t.Fatalf("created %v, want %s", r.created, tc.want)
			}
		})
	}
	r := &testReleaser{versions: append(versions, versions[0].IncrementPatch())}
	for command, want := range map[string]string{"list": "v0.0.0\nv0.0.1\n", "latest": "v0.0.0\n", "version": "Version:"} {
		if got := runCommand(t, r, command); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want %q", command, got, want)
		}
	}
	failure := errors.New("git failed")
	for _, command := range []string{"latest", "list", "major", "minor", "patch"} {
		t.Run(command+"/retrieve", func(t *testing.T) { expectFailure(t, &testReleaser{retrieveErr: failure}, command, failure) })
		if command != "latest" && command != "list" {
			t.Run(command+"/create", func(t *testing.T) {
				expectFailure(t, &testReleaser{versions: versions, createErr: failure}, command, failure)
			})
		}
	}
}

func expectFailure(t *testing.T, r *testReleaser, command string, want error) {
	t.Helper()
	defer func() {
		if got := recover(); got != want {
			t.Fatalf("panic = %v, want %v", got, want)
		}
	}()
	runCommand(t, r, command)
}

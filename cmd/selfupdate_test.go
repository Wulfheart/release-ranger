package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wulfheart/release-ranger/selfupdate"
)

// selfUpdateFixture serves the latest release tag v0.3.0 with a macOS package
// and runs the command against it with the given installed version and
// terminal input.
func selfUpdateFixture(t *testing.T, installed, input string, args ...string) (string, []string, error) {
	return selfUpdateFixtureTag(t, "v0.3.0", installed, input, args...)
}

// selfUpdateFixtureTag serves tag as the latest release. An empty tag makes
// the release lookup fail.
func selfUpdateFixtureTag(t *testing.T, tag, installed, input string, args ...string) (string, []string, error) {
	t.Helper()
	const pkg = "rer-macos-universal-v0.3.0.pkg"
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	sum := sha256.Sum256([]byte("package"))
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if tag == "" {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://example.test/v0.3.0","assets":[
			{"name":%q,"browser_download_url":%q},
			{"name":"SHA256SUMS","browser_download_url":%q}]}`, tag, pkg, srv.URL+"/pkg", srv.URL+"/sums")
	})
	mux.HandleFunc("/repos/o/r/compare/v0.2.0...v0.3.0", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"total_commits":3,"commits":[
			{"sha":"1111111aaa","commit":{"message":"Add a feature (#1)\n\nBody"}},
			{"sha":"2222222bbb","commit":{"message":"Fix a bug (#2)"}}]}`)
	})
	mux.HandleFunc("/pkg", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "package") })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), pkg)
	})

	var ran []string
	originalInstaller, originalVersion := newInstaller, version
	t.Cleanup(func() {
		newInstaller, version, dryRun = originalInstaller, originalVersion, false
		rootCmd.SetArgs(nil)
		rootCmd.SetIn(nil)
		rootCmd.SetOut(nil)
	})
	version = installed
	newInstaller = func(out io.Writer) *selfupdate.Installer {
		return &selfupdate.Installer{
			Client: &selfupdate.Client{API: srv.URL, Repo: "o/r"},
			GOOS:   "darwin", GOARCH: "arm64", Executable: selfupdate.MacInstallPath,
			TempDir: t.TempDir(), Out: out,
			Run: func(name string, args ...string) error {
				ran = append([]string{name}, args...)
				return nil
			},
		}
	}
	var out bytes.Buffer
	rootCmd.SetIn(strings.NewReader(input))
	rootCmd.SetOut(&out)
	rootCmd.SetArgs(append([]string{"self-update"}, args...))
	err := rootCmd.Execute()
	return out.String(), ran, err
}

func TestSelfUpdate(t *testing.T) {
	changes := "Changes since v0.2.0:\n  2222222 Fix a bug (#2)\n  1111111 Add a feature (#1)\n  ... and 1 more\n"

	t.Run("up to date", func(t *testing.T) {
		out, ran, err := selfUpdateFixture(t, "v0.3.0", "")
		if err != nil || out != "rer v0.3.0 is up to date.\n" || ran != nil {
			t.Fatalf("out = %q, ran %q, err %v", out, ran, err)
		}
	})
	t.Run("install", func(t *testing.T) {
		out, ran, err := selfUpdateFixture(t, "v0.2.0", "\n")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"v0.2.0 -> v0.3.0", changes, "Install v0.3.0? [Y/n] "} {
			if !strings.Contains(out, want) {
				t.Errorf("output %q lacks %q", out, want)
			}
		}
		if len(ran) != 2 || ran[0] != "open" || !strings.Contains(ran[1], "rer-macos-universal-v0.3.0-") {
			t.Fatalf("ran %q", ran)
		}
	})
	for _, input := range []string{"n\n", "no\n", "", "later\n"} {
		t.Run(fmt.Sprintf("decline %q", input), func(t *testing.T) {
			out, ran, err := selfUpdateFixture(t, "v0.2.0", input)
			if err != nil || ran != nil || !strings.HasSuffix(out, "Update cancelled.\n") {
				t.Fatalf("out = %q, ran %q, err %v", out, ran, err)
			}
		})
	}
	t.Run("dry run", func(t *testing.T) {
		out, ran, err := selfUpdateFixture(t, "v0.2.0", "y\n", "--dry-run")
		if err != nil || ran != nil || !strings.Contains(out, changes) || strings.Contains(out, "[Y/n]") {
			t.Fatalf("out = %q, ran %q, err %v", out, ran, err)
		}
	})
	t.Run("changes unavailable", func(t *testing.T) {
		out, ran, err := selfUpdateFixture(t, "v0.1.0", "y\n")
		if err != nil || !strings.Contains(out, "Could not list the changes") || len(ran) != 2 {
			t.Fatalf("out = %q, ran %q, err %v", out, ran, err)
		}
	})
	t.Run("release lookup fails", func(t *testing.T) {
		_, _, err := selfUpdateFixtureTag(t, "", "v0.2.0", "")
		if err == nil || !strings.Contains(err.Error(), "503") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("invalid release tag", func(t *testing.T) {
		_, _, err := selfUpdateFixtureTag(t, "nightly", "v0.2.0", "")
		if err == nil || !strings.Contains(err.Error(), "not a semantic version") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("development build", func(t *testing.T) {
		_, _, err := selfUpdateFixture(t, "dev", "")
		if err == nil || !strings.Contains(err.Error(), "development build") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestNewInstaller(t *testing.T) {
	for _, tc := range []struct{ github, gh, want string }{{"a", "b", "a"}, {"", "b", "b"}} {
		t.Setenv("GITHUB_TOKEN", tc.github)
		t.Setenv("GH_TOKEN", tc.gh)
		inst := newInstaller(io.Discard)
		if inst.Client.Token != tc.want || inst.Client.Repo != selfupdate.DefaultRepo || inst.Executable == "" {
			t.Fatalf("installer = %+v, client %+v", inst, inst.Client)
		}
	}
}

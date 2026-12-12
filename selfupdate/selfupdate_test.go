package selfupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			if got := r.Header.Get("Authorization"); got != "Bearer secret" {
				t.Errorf("Authorization = %q", got)
			}
			if got := r.Header.Get("User-Agent"); got != "test" {
				t.Errorf("User-Agent = %q", got)
			}
			fmt.Fprint(w, `{"tag_name":"v1.1.0","html_url":"https://example.test/v1.1.0",
				"assets":[{"name":"a.pkg","browser_download_url":"https://example.test/a.pkg"}]}`)
		case "/repos/o/r/compare/v1.0.0...v1.1.0":
			fmt.Fprint(w, `{"total_commits":3,"commits":[
				{"sha":"aaaaaaaaaa","commit":{"message":"First change\n\nDetails"}},
				{"sha":"bbbbbbbbbb","commit":{"message":"Second change"}}]}`)
		case "/download":
			if got := r.Header.Get("Authorization"); got != "" {
				t.Errorf("download sent Authorization %q", got)
			}
			fmt.Fprint(w, "payload")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{API: srv.URL + "/", Repo: "o/r", Token: "secret", UserAgent: "test"}
	ctx := context.Background()

	rel, err := c.LatestRelease(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := rel.Asset("a.pkg"); rel.Tag != "v1.1.0" || !ok || a.URL != "https://example.test/a.pkg" {
		t.Fatalf("release = %+v", rel)
	}
	if _, ok := rel.Asset("missing"); ok {
		t.Fatal("found a missing asset")
	}

	commits, total, err := c.Changes(ctx, "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, commit := range commits {
		got = append(got, commit.ShortSHA()+" "+commit.Subject())
	}
	if want := []string{"bbbbbbb Second change", "aaaaaaa First change"}; !reflect.DeepEqual(got, want) || total != 3 {
		t.Fatalf("changes = %q (%d), want %q (3)", got, total, want)
	}
	if _, _, err := c.Changes(ctx, "v0.9.0", "v1.1.0"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("unknown range error = %v", err)
	}
	if got := (Commit{SHA: "abc"}).ShortSHA(); got != "abc" {
		t.Fatalf("ShortSHA = %q", got)
	}

	var buf bytes.Buffer
	if err := c.Download(ctx, srv.URL+"/download", &buf); err != nil || buf.String() != "payload" {
		t.Fatalf("download = %q, %v", buf.String(), err)
	}
}

func TestClientErrors(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			fmt.Fprint(w, `{}`)
		case "/truncated":
			w.Header().Set("Content-Length", "100")
			fmt.Fprint(w, "short")
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	c := &Client{API: srv.URL, Repo: "o/r"}
	if _, err := c.LatestRelease(ctx); err == nil || !strings.Contains(err.Error(), "no tag") {
		t.Fatalf("empty release error = %v", err)
	}
	if _, err := (&Client{API: srv.URL, Repo: "x/y"}).LatestRelease(ctx); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("server error = %v", err)
	}
	if err := c.Download(ctx, srv.URL+"/truncated", io.Discard); err == nil || !strings.Contains(err.Error(), "download") {
		t.Fatalf("truncated download error = %v", err)
	}
	if err := c.Download(ctx, "http://bad host/", io.Discard); err == nil {
		t.Fatal("expected an error for an invalid URL")
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	if err := c.Download(ctx, closed.URL, io.Discard); err == nil {
		t.Fatal("expected an error for an unreachable server")
	}
}

// assetServer publishes a release whose assets serve the given bodies, plus a
// SHA256SUMS file with their real checksums unless sums overrides one.
func assetServer(t *testing.T, bodies, sums map[string]string) *Release {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "SHA256SUMS" {
			for n, body := range bodies {
				hash := sha256.Sum256([]byte(body))
				sum := hex.EncodeToString(hash[:])
				if override, ok := sums[n]; ok {
					sum = override
				}
				fmt.Fprintf(w, "%s  %s\n", sum, n)
			}
			return
		}
		body, ok := bodies[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	rel := &Release{Tag: "v1.1.0", Assets: []Asset{{Name: "SHA256SUMS", URL: srv.URL + "/SHA256SUMS"}}}
	for name := range bodies {
		rel.Assets = append(rel.Assets, Asset{Name: name, URL: srv.URL + "/" + name})
	}
	return rel
}

// recorder records the commands an installer runs and returns err.
type recorder struct {
	ran [][]string
	err error
}

func (r *recorder) run(name string, args ...string) error {
	r.ran = append(r.ran, append([]string{name}, args...))
	return r.err
}

func owner(tool string) func(string, ...string) bool {
	return func(name string, args ...string) bool { return name == tool && args[len(args)-1] == "/usr/bin/rer" }
}

func never(string, ...string) bool { return false }

func TestPlan(t *testing.T) {
	for _, tc := range []struct {
		name   string
		inst   Installer
		want   Method
		errMsg string
	}{
		{"mac", Installer{GOOS: "darwin", GOARCH: "arm64"},
			Method{Asset: "rer-macos-universal-v1.1.0.pkg", Command: []string{"open"}}, ""},
		{"deb", Installer{GOOS: "linux", GOARCH: "amd64", Executable: "/usr/bin/rer", Owns: owner("dpkg")},
			Method{Asset: "rer-linux-amd64-v1.1.0.deb", Command: []string{"sudo", "dpkg", "-i"}}, ""},
		{"rpm as root", Installer{GOOS: "linux", GOARCH: "amd64", Executable: "/usr/bin/rer", IsRoot: true, Owns: owner("rpm")},
			Method{Asset: "rer-linux-amd64-v1.1.0.rpm", Command: []string{"rpm", "-U"}}, ""},
		{"binary", Installer{GOOS: "linux", GOARCH: "amd64", Executable: "/home/me/bin/rer", Owns: owner("dpkg")},
			Method{Asset: "rer-linux-v1.1.0", Replace: true}, ""},
		{"unknown binary", Installer{GOOS: "linux", GOARCH: "amd64"}, Method{}, "cannot locate the running rer binary"},
		{"linux arm64", Installer{GOOS: "linux", GOARCH: "arm64"}, Method{}, "no release build for linux/arm64"},
		{"windows", Installer{GOOS: "windows", GOARCH: "amd64"}, Method{}, "no release build for windows/amd64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.inst.Plan("v1.1.0")
			if tc.errMsg != "" {
				if err == nil || err.Error() != tc.errMsg {
					t.Fatalf("error = %v, want %s", err, tc.errMsg)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Plan = %+v, %v, want %+v", got, err, tc.want)
			}
		})
	}
}

func TestInstallMacOpensPackage(t *testing.T) {
	const pkg = "rer-macos-universal-v1.1.0.pkg"
	for _, exe := range []string{"/opt/rer", MacInstallPath} {
		rel := assetServer(t, map[string]string{pkg: "package"}, nil)
		var out bytes.Buffer
		var opened string
		inst := &Installer{
			Client: &Client{}, GOOS: "darwin", GOARCH: "arm64", Executable: exe, TempDir: t.TempDir(), Out: &out,
			Run: func(name string, args ...string) error {
				opened = name + " " + filepath.Base(args[0])
				data, err := os.ReadFile(args[0])
				if err != nil || string(data) != "package" {
					t.Errorf("package at run time = %q, %v", data, err)
				}
				return nil
			},
		}
		if err := inst.Install(context.Background(), rel); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(opened, "open rer-macos-universal-v1.1.0-") || !strings.HasSuffix(opened, ".pkg") {
			t.Fatalf("opened %q", opened)
		}
		if entries, _ := os.ReadDir(inst.TempDir); len(entries) != 1 {
			t.Fatalf("Installer needs the package after open returns, have %v", entries)
		}
		if hint := strings.Contains(out.String(), "This rer runs from /opt/rer"); hint != (exe == "/opt/rer") {
			t.Fatalf("output for %s = %q", exe, out.String())
		}
	}
}

func TestInstallLinuxPackage(t *testing.T) {
	const deb = "rer-linux-amd64-v1.1.0.deb"
	for _, failure := range []error{nil, errors.New("dpkg failed")} {
		rel := assetServer(t, map[string]string{deb: "deb"}, nil)
		rec := &recorder{err: failure}
		var out bytes.Buffer
		inst := &Installer{
			Client: &Client{}, GOOS: "linux", GOARCH: "amd64", Executable: "/usr/bin/rer",
			TempDir: t.TempDir(), Out: &out, Owns: owner("dpkg"), Run: rec.run,
		}
		err := inst.Install(context.Background(), rel)
		if !errors.Is(err, failure) || (failure == nil) != strings.Contains(out.String(), "Installed v1.1.0") {
			t.Fatalf("error = %v, want %v, output %q", err, failure, out.String())
		}
		if len(rec.ran) != 1 || strings.Join(rec.ran[0][:3], " ") != "sudo dpkg -i" {
			t.Fatalf("ran %q", rec.ran)
		}
		if entries, _ := os.ReadDir(inst.TempDir); len(entries) != 0 {
			t.Fatalf("kept the package: %v", entries)
		}
	}
}

func TestInstallLinuxReplacesBinary(t *testing.T) {
	rel := assetServer(t, map[string]string{"rer-linux-v1.1.0": "new binary"}, nil)
	exe := filepath.Join(t.TempDir(), "rer")
	if err := os.WriteFile(exe, []byte("old binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	inst := &Installer{
		Client: &Client{}, GOOS: "linux", GOARCH: "amd64", Executable: exe, Out: &bytes.Buffer{},
		Owns: never, Run: rec.run,
	}
	if err := inst.Install(context.Background(), rel); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil || string(data) != "new binary" || rec.ran != nil {
		t.Fatalf("binary = %q, %v, ran %q", data, err, rec.ran)
	}
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != 1 {
		t.Fatalf("left temporary files: %v", entries)
	}
}

func TestInstallErrors(t *testing.T) {
	const pkg = "rer-macos-universal-v1.1.0.pkg"
	mac := func(tempDir string) *Installer {
		return &Installer{Client: &Client{}, GOOS: "darwin", TempDir: tempDir, Out: &bytes.Buffer{},
			Run: func(name string, args ...string) error {
				t.Errorf("ran %s %q", name, args)
				return nil
			}}
	}
	good := map[string]string{pkg: "package"}
	noSums := assetServer(t, good, nil)
	noSums.Assets = noSums.Assets[1:]
	brokenSums := assetServer(t, good, nil)
	brokenSums.Assets[0].URL += "-missing"
	unlisted := assetServer(t, good, nil)
	unlisted.Assets[0] = assetServer(t, map[string]string{"other": "x"}, nil).Assets[0]
	lost := assetServer(t, good, nil)
	lost.Assets[1].URL += "-missing"
	tampered := assetServer(t, map[string]string{pkg: "tampered"}, map[string]string{pkg: strings.Repeat("0", 64)})

	for _, tc := range []struct {
		name string
		inst *Installer
		rel  *Release
		want string
	}{
		{"unsupported platform", &Installer{GOOS: "plan9"}, &Release{}, "no release build"},
		{"missing asset", mac(""), assetServer(t, nil, nil), "has no asset"},
		{"missing SHA256SUMS", mac(""), noSums, "has no SHA256SUMS"},
		{"SHA256SUMS unavailable", mac(""), brokenSums, "404"},
		{"asset not in SHA256SUMS", mac(""), unlisted, "lists no checksum"},
		{"download fails", mac(t.TempDir()), lost, "404"},
		{"bad checksum", mac(t.TempDir()), tampered, "checksum mismatch for " + pkg},
		{"no download directory", mac(filepath.Join(t.TempDir(), "missing")), assetServer(t, good, nil), "run again with sudo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.inst.Install(context.Background(), tc.rel)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if tc.inst.TempDir != "" {
				if entries, _ := os.ReadDir(tc.inst.TempDir); len(entries) != 0 {
					t.Fatalf("kept unverified download: %v", entries)
				}
			}
		})
	}

	t.Run("binary not replaceable", func(t *testing.T) {
		// A non-empty directory in place of the binary makes the rename fail.
		exe := filepath.Join(t.TempDir(), "rer")
		if err := os.MkdirAll(filepath.Join(exe, "keep"), 0o755); err != nil {
			t.Fatal(err)
		}
		rel := assetServer(t, map[string]string{"rer-linux-v1.1.0": "new"}, nil)
		inst := &Installer{Client: &Client{}, GOOS: "linux", GOARCH: "amd64", Executable: exe, Out: &bytes.Buffer{}, Owns: never}
		if err := inst.Install(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "replace "+exe) {
			t.Fatalf("error = %v", err)
		}
		if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != 1 {
			t.Fatalf("left temporary files: %v", entries)
		}
	})
}

func TestChecksum(t *testing.T) {
	sums := []byte("abc  one\nDEF *two\nbroken line here\n")
	if got, err := checksum(sums, "two"); err != nil || got != "def" {
		t.Fatalf("checksum = %q, %v", got, err)
	}
}

func TestCommands(t *testing.T) {
	if err := RunAttached("true"); err != nil {
		t.Fatal(err)
	}
	if !CommandSucceeds("true") || CommandSucceeds("false") {
		t.Fatal("CommandSucceeds does not reflect the exit status")
	}
}

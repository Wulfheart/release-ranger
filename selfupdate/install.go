package selfupdate

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MacInstallPath is where the macOS package installs rer.
const MacInstallPath = "/usr/local/bin/rer"

// Installer downloads a release and installs it for one platform.
type Installer struct {
	Client     *Client
	GOOS       string
	GOARCH     string
	Executable string // resolved path of the running rer binary
	IsRoot     bool
	TempDir    string // directory for downloaded packages; empty uses os.TempDir
	Out        io.Writer
	// Run runs an external command with the terminal attached.
	Run func(name string, args ...string) error
	// Owns runs a package manager query and reports whether it succeeded.
	Owns func(name string, args ...string) bool
}

// RunAttached runs a command with the current process's stdio attached.
func RunAttached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// CommandSucceeds reports whether a command exits with status zero.
func CommandSucceeds(name string, args ...string) bool {
	return exec.Command(name, args...).Run() == nil
}

// Method describes how Install puts a release in place.
type Method struct {
	Asset   string   // release asset to download
	Command []string // command run with the downloaded file appended
	Replace bool     // replace the running executable with the asset
}

// Plan picks the install method for the platform and the current binary.
func (i *Installer) Plan(tag string) (Method, error) {
	switch {
	case i.GOOS == "darwin":
		return Method{Asset: "rer-macos-universal-" + tag + ".pkg", Command: []string{"open"}}, nil
	case i.GOOS == "linux" && i.GOARCH == "amd64":
		if i.Executable == "" {
			return Method{}, errors.New("cannot locate the running rer binary")
		}
		if i.Owns("dpkg", "-S", i.Executable) {
			return Method{Asset: "rer-linux-amd64-" + tag + ".deb", Command: i.privileged("dpkg", "-i")}, nil
		}
		if i.Owns("rpm", "-qf", i.Executable) {
			return Method{Asset: "rer-linux-amd64-" + tag + ".rpm", Command: i.privileged("rpm", "-U")}, nil
		}
		return Method{Asset: "rer-linux-" + tag, Replace: true}, nil
	}
	return Method{}, fmt.Errorf("no release build for %s/%s", i.GOOS, i.GOARCH)
}

func (i *Installer) privileged(args ...string) []string {
	if i.IsRoot {
		return args
	}
	return append([]string{"sudo"}, args...)
}

// Install downloads the platform's asset of rel, verifies it against the
// release's SHA256SUMS and installs it.
func (i *Installer) Install(ctx context.Context, rel *Release) error {
	method, err := i.Plan(rel.Tag)
	if err != nil {
		return err
	}
	asset, ok := rel.Asset(method.Asset)
	if !ok {
		return fmt.Errorf("release %s has no asset %s", rel.Tag, method.Asset)
	}
	want, err := i.expectedSum(ctx, rel, asset.Name)
	if err != nil {
		return err
	}

	// A replacement is downloaded next to the binary so the final rename is
	// atomic. Packages keep their name so installers show what they open.
	dir, pattern, mode := i.TempDir, packagePattern(asset.Name), os.FileMode(0o644)
	if method.Replace {
		dir, pattern, mode = filepath.Dir(i.Executable), ".rer-update-*", 0o755
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return fmt.Errorf("cannot create the download file (run again with sudo?): %w", err)
	}
	fmt.Fprintf(i.Out, "Downloading %s\n", asset.Name)
	if err := fetch(ctx, i.Client, asset.URL, f, mode, want); err != nil {
		os.Remove(f.Name())
		return err
	}

	if method.Replace {
		if err := os.Rename(f.Name(), i.Executable); err != nil {
			os.Remove(f.Name())
			return fmt.Errorf("replace %s (run again with sudo?): %w", i.Executable, err)
		}
		fmt.Fprintf(i.Out, "Installed %s to %s\n", rel.Tag, i.Executable)
		return nil
	}

	args := append(append([]string{}, method.Command[1:]...), f.Name())
	fmt.Fprintf(i.Out, "Running %s %s\n", method.Command[0], strings.Join(args, " "))
	err = i.Run(method.Command[0], args...)
	if i.GOOS != "darwin" {
		// open returns before Installer reads the package, so only the
		// Linux package managers are done with the file here.
		os.Remove(f.Name())
	}
	if err != nil {
		return fmt.Errorf("%s %s: %w", method.Command[0], strings.Join(args, " "), err)
	}
	if i.GOOS != "darwin" {
		fmt.Fprintf(i.Out, "Installed %s\n", rel.Tag)
		return nil
	}
	fmt.Fprintf(i.Out, "Finish the installation in the Installer window. It installs rer to %s.\n", MacInstallPath)
	if i.Executable != MacInstallPath {
		fmt.Fprintf(i.Out, "This rer runs from %s. Remove it or put %s first in your PATH.\n",
			i.Executable, filepath.Dir(MacInstallPath))
	}
	return nil
}

// packagePattern turns rer-x.pkg into the os.CreateTemp pattern rer-x-*.pkg.
func packagePattern(name string) string {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext) + "-*" + ext
}

func (i *Installer) expectedSum(ctx context.Context, rel *Release, name string) (string, error) {
	sums, ok := rel.Asset("SHA256SUMS")
	if !ok {
		return "", fmt.Errorf("release %s has no SHA256SUMS", rel.Tag)
	}
	var data bytes.Buffer
	if err := i.Client.Download(ctx, sums.URL, &data); err != nil {
		return "", err
	}
	return checksum(data.Bytes(), name)
}

// fetch downloads rawURL into f, closes f and checks the SHA-256 of the data.
func fetch(ctx context.Context, c *Client, rawURL string, f *os.File, mode os.FileMode, want string) error {
	hash := sha256.New()
	err := f.Chmod(mode)
	if err == nil {
		err = c.Download(ctx, rawURL, io.MultiWriter(f, hash))
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != want {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", filepath.Base(rawURL), got, want)
	}
	return nil
}

// checksum returns the SHA-256 listed for name in a SHA256SUMS file.
func checksum(sums []byte, name string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(sums))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS lists no checksum for %s", name)
}

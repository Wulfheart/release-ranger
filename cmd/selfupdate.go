package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Masterminds/semver"
	"github.com/spf13/cobra"
	"github.com/wulfheart/release-ranger/selfupdate"
)

// newInstaller builds the installer for this machine. Tests replace it.
var newInstaller = func(out io.Writer) *selfupdate.Installer {
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		token = os.Getenv("GH_TOKEN")
	}
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return &selfupdate.Installer{
		Client: &selfupdate.Client{
			API:       selfupdate.DefaultAPI,
			Repo:      selfupdate.DefaultRepo,
			Token:     token,
			UserAgent: "release-ranger/" + version,
			HTTP:      &http.Client{Timeout: 5 * time.Minute},
		},
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		Executable: exe,
		IsRoot:     os.Geteuid() == 0,
		Out:        out,
		Run:        selfupdate.RunAttached,
		Owns:       selfupdate.CommandSucceeds,
	}
}

var selfUpdateCmd = &cobra.Command{
	Use:          "self-update",
	Short:        "Update rer to the latest release",
	Long:         "Checks GitHub for a newer release, lists the changes since the installed version and installs the update after confirmation.",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return selfUpdate(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout())
	},
}

func selfUpdate(ctx context.Context, in io.Reader, out io.Writer) error {
	current, err := semver.NewVersion(version)
	if err != nil {
		return fmt.Errorf("this rer is a development build (%q) and cannot be compared with releases", version)
	}
	installer := newInstaller(out)
	rel, err := installer.Client.LatestRelease(ctx)
	if err != nil {
		return err
	}
	latest, err := semver.NewVersion(rel.Tag)
	if err != nil {
		return fmt.Errorf("latest release tag %q is not a semantic version", rel.Tag)
	}
	if !latest.GreaterThan(current) {
		fmt.Fprintf(out, "rer %s is up to date.\n", version)
		return nil
	}

	fmt.Fprintf(out, "A new version of rer is available: %s -> %s\n", version, rel.Tag)
	if rel.URL != "" {
		fmt.Fprintln(out, rel.URL)
	}
	commits, total, err := installer.Client.Changes(ctx, version, rel.Tag)
	if err != nil {
		fmt.Fprintf(out, "\nCould not list the changes: %v\n", err)
	} else {
		fmt.Fprintf(out, "\nChanges since %s:\n", version)
		for _, c := range commits {
			fmt.Fprintf(out, "  %s %s\n", c.ShortSHA(), c.Subject())
		}
		if more := total - len(commits); more > 0 {
			fmt.Fprintf(out, "  ... and %d more\n", more)
		}
	}
	fmt.Fprintln(out)

	if dryRun {
		fmt.Fprintf(out, "Dry run: %s was not installed.\n", rel.Tag)
		return nil
	}
	if !confirm(in, out, fmt.Sprintf("Install %s? [Y/n] ", rel.Tag)) {
		fmt.Fprintln(out, "Update cancelled.")
		return nil
	}
	return installer.Install(ctx, rel)
}

// confirm asks a yes/no question that defaults to yes. It returns false when
// the input ends without an answer.
func confirm(in io.Reader, out io.Writer, question string) bool {
	fmt.Fprint(out, question)
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		fmt.Fprintln(out)
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "y", "yes":
		return true
	}
	return false
}

func init() {
	rootCmd.AddCommand(selfUpdateCmd)
}

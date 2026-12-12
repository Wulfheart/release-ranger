// Package selfupdate finds newer Release Ranger releases on GitHub and
// installs them for the current platform.
package selfupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	// DefaultAPI is the GitHub REST API endpoint.
	DefaultAPI = "https://api.github.com"
	// DefaultRepo is the repository that publishes Release Ranger.
	DefaultRepo = "Wulfheart/release-ranger"
)

// Client talks to the GitHub REST API for one repository.
type Client struct {
	API       string
	Repo      string
	Token     string
	UserAgent string
	HTTP      *http.Client
}

// Release is a published GitHub release.
type Release struct {
	Tag    string  `json:"tag_name"`
	URL    string  `json:"html_url"`
	Assets []Asset `json:"assets"`
}

// Asset is a file attached to a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Commit is one commit between two releases.
type Commit struct {
	SHA     string
	Message string
}

// Subject returns the first line of the commit message.
func (c Commit) Subject() string {
	subject, _, _ := strings.Cut(c.Message, "\n")
	return strings.TrimSpace(subject)
}

// ShortSHA returns the abbreviated commit hash.
func (c Commit) ShortSHA() string {
	if len(c.SHA) > 7 {
		return c.SHA[:7]
	}
	return c.SHA
}

// Asset returns the release asset with the given name.
func (r *Release) Asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// LatestRelease returns the newest release that is neither a draft nor a
// prerelease.
func (c *Client) LatestRelease(ctx context.Context) (*Release, error) {
	var rel Release
	if err := c.getJSON(ctx, "/repos/"+c.Repo+"/releases/latest", &rel); err != nil {
		return nil, fmt.Errorf("fetch latest release: %w", err)
	}
	if rel.Tag == "" {
		return nil, fmt.Errorf("fetch latest release: response has no tag")
	}
	return &rel, nil
}

// Changes returns the commits that head adds to base, newest first, and the
// total number of commits GitHub reports for the range.
func (c *Client) Changes(ctx context.Context, base, head string) ([]Commit, int, error) {
	var cmp struct {
		Total   int `json:"total_commits"`
		Commits []struct {
			SHA    string `json:"sha"`
			Commit struct {
				Message string `json:"message"`
			} `json:"commit"`
		} `json:"commits"`
	}
	path := "/repos/" + c.Repo + "/compare/" + url.PathEscape(base) + "..." + url.PathEscape(head) + "?per_page=100"
	if err := c.getJSON(ctx, path, &cmp); err != nil {
		return nil, 0, fmt.Errorf("compare %s with %s: %w", base, head, err)
	}
	commits := make([]Commit, 0, len(cmp.Commits))
	for i := len(cmp.Commits) - 1; i >= 0; i-- {
		commits = append(commits, Commit{SHA: cmp.Commits[i].SHA, Message: cmp.Commits[i].Commit.Message})
	}
	return commits, cmp.Total, nil
}

// Download writes the body of rawURL to w.
func (c *Client) Download(ctx context.Context, rawURL string, w io.Writer) error {
	resp, err := c.do(ctx, rawURL, "application/octet-stream", false)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err := io.Copy(w, resp.Body); err != nil {
		return fmt.Errorf("download %s: %w", rawURL, err)
	}
	return nil
}

func (c *Client) getJSON(ctx context.Context, path string, v any) error {
	resp, err := c.do(ctx, strings.TrimRight(c.API, "/")+path, "application/vnd.github+json", true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(v)
}

func (c *Client) do(ctx context.Context, rawURL, accept string, auth bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if auth && c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s: %s", rawURL, resp.Status, strings.TrimSpace(string(body)))
	}
	return resp, nil
}

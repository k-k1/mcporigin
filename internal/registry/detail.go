package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Latest is the version to ask Detail for to get a server's latest one.
const Latest = "latest"

// Detail is one server version with what the list mcporigin keeps leaves out: how many local
// packages it has.
type Detail struct {
	Entry
	Packages int
}

// Detail returns one version of a server, a deleted one included, or nil when the Registry says it
// has none. Only the Registry's own "not found" counts as that: any other 404 is an error, so that
// a proxy or a moved route does not read as servers that are gone.
func (c *Client) Detail(ctx context.Context, name, version string) (*Detail, error) {
	u := strings.TrimRight(c.BaseURL, "/") + "/v0/servers/" + url.PathEscape(name) + "/versions/" + url.PathEscape(version) + "?include_deleted=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		var problem struct {
			Status int    `json:"status"`
			Detail string `json:"detail"`
		}
		if json.Unmarshal(b, &problem) == nil && problem.Status == http.StatusNotFound && problem.Detail == "Server not found" {
			return nil, nil
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	var w struct {
		Server struct {
			Name     string            `json:"name"`
			Version  string            `json:"version"`
			Title    string            `json:"title"`
			Packages []json.RawMessage `json:"packages"`
			Remotes  []Remote          `json:"remotes"`
		} `json:"server"`
		Meta struct {
			Official struct {
				Status    string `json:"status"`
				UpdatedAt string `json:"updatedAt"`
			} `json:"io.modelcontextprotocol.registry/official"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	s, m := w.Server, w.Meta.Official
	if s.Name != name || s.Version == "" || m.Status == "" || (version != Latest && s.Version != version) {
		return nil, fmt.Errorf("GET %s: the answer is not that server's", u)
	}
	return &Detail{
		Entry:    Entry{Name: s.Name, Version: s.Version, Title: s.Title, Status: m.Status, UpdatedAt: m.UpdatedAt, Remotes: s.Remotes},
		Packages: len(s.Packages),
	}, nil
}

// Package registry lists the official MCP Registry and keeps only what mcporigin judges: the latest
// version of every server that has a remote.
package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// DefaultBaseURL is the official Registry.
const DefaultBaseURL = "https://registry.modelcontextprotocol.io"

// Entry is one server version as mcporigin keeps it. Publisher-provided metadata is deliberately
// absent: it is the publisher's own claim and never an input (SPEC.md, Inputs).
type Entry struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	WebsiteURL  string   `json:"websiteUrl,omitempty"`
	Status      string   `json:"status"`
	UpdatedAt   string   `json:"updatedAt,omitempty"`
	Remotes     []Remote `json:"remotes"`
}

// Remote is one remote of an entry.
type Remote struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type wireList struct {
	Servers []struct {
		Server struct {
			Name        string `json:"name"`
			Version     string `json:"version"`
			Title       string `json:"title"`
			Description string `json:"description"`
			WebsiteURL  string `json:"websiteUrl"`
			Remotes     []struct {
				Type string `json:"type"`
				URL  string `json:"url"`
			} `json:"remotes"`
		} `json:"server"`
		Meta struct {
			Official struct {
				Status          string `json:"status"`
				StatusChangedAt string `json:"statusChangedAt"`
				PublishedAt     string `json:"publishedAt"`
				UpdatedAt       string `json:"updatedAt"`
				IsLatest        bool   `json:"isLatest"`
			} `json:"io.modelcontextprotocol.registry/official"`
		} `json:"_meta"`
	} `json:"servers"`
	Metadata struct {
		NextCursor string `json:"nextCursor"`
	} `json:"metadata"`
}

// Client pages through a registry that speaks the generic registry API.
type Client struct {
	BaseURL   string
	HTTP      *http.Client
	UserAgent string
	// PageDelay spaces page requests; the Registry is a shared public service.
	PageDelay time.Duration
}

// ListLatest returns the latest version of every server with at least one remote, deleted ones
// included so that a client can warn about definitions made from them. Sorted by name.
func (c *Client) ListLatest(ctx context.Context) ([]Entry, error) {
	var out []Entry
	cursor := ""
	for page := 0; ; page++ {
		if page > 0 && c.PageDelay > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.PageDelay):
			}
		}
		q := url.Values{"version": {"latest"}, "limit": {"100"}, "include_deleted": {"true"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		list, err := c.get(ctx, strings.TrimRight(c.BaseURL, "/")+"/v0/servers?"+q.Encode())
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", page, err)
		}
		for _, s := range list.Servers {
			if len(s.Server.Remotes) == 0 {
				continue
			}
			e := Entry{
				Name: s.Server.Name, Version: s.Server.Version, Title: s.Server.Title,
				Description: s.Server.Description, WebsiteURL: s.Server.WebsiteURL,
				Status: s.Meta.Official.Status, UpdatedAt: s.Meta.Official.UpdatedAt,
			}
			for _, r := range s.Server.Remotes {
				e.Remotes = append(e.Remotes, Remote{Type: r.Type, URL: r.URL})
			}
			out = append(out, e)
		}
		next := list.Metadata.NextCursor
		if next == "" || next == cursor {
			break
		}
		cursor = next
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Version < out[j].Version
	})
	return dedupe(out), nil
}

// dedupe keeps one entry per name. version=latest should already guarantee that; a registry that
// answers otherwise must not make one server count twice.
func dedupe(in []Entry) []Entry {
	out := in[:0]
	for i, e := range in {
		if i > 0 && in[i-1].Name == e.Name {
			out[len(out)-1] = e
			continue
		}
		out = append(out, e)
	}
	return out
}

func (c *Client) get(ctx context.Context, u string) (*wireList, error) {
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
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("GET %s: %s: %s", u, resp.Status, strings.TrimSpace(string(b)))
	}
	var l wireList
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&l); err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	return &l, nil
}

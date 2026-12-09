package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Version is one version of a server with the times the Registry keeps for it, from which an
// earlier state of the Registry can be put together (SPEC.md, History: backfill).
type Version struct {
	Entry
	PublishedAt     string `json:"publishedAt"`
	StatusChangedAt string `json:"statusChangedAt,omitempty"`
	IsLatest        bool   `json:"isLatest"`
}

// versionAttempts is how often one page of the long walk over every version is asked for.
const versionAttempts = 4

// ListVersions returns every version of every server, those without a remote too: a server whose
// newer version dropped its remote has to leave the later states. It is for the backfill, not for
// the daily runs.
func (c *Client) ListVersions(ctx context.Context) ([]Version, error) {
	var out []Version
	cursor := ""
	seen := map[string]bool{}
	wait := func(d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}
	for page := 0; ; page++ {
		if page > 0 && c.PageDelay > 0 {
			if err := wait(c.PageDelay); err != nil {
				return nil, err
			}
		}
		q := url.Values{"limit": {"100"}, "include_deleted": {"true"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		u := strings.TrimRight(c.BaseURL, "/") + "/v0/servers?" + q.Encode()
		list, err := c.getQuiet(ctx, u)
		for attempt := 1; err != nil && attempt < versionAttempts; attempt++ {
			if werr := wait(time.Duration(attempt) * 10 * c.PageDelay); werr != nil {
				return nil, werr
			}
			list, err = c.getQuiet(ctx, u)
		}
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", page, err)
		}
		for _, s := range list.Servers {
			m := s.Meta.Official
			v := Version{
				Entry: Entry{
					Name: s.Server.Name, Version: s.Server.Version, Title: s.Server.Title,
					Description: s.Server.Description, WebsiteURL: s.Server.WebsiteURL,
					Status: m.Status, UpdatedAt: m.UpdatedAt,
				},
				PublishedAt: m.PublishedAt, StatusChangedAt: m.StatusChangedAt, IsLatest: m.IsLatest,
			}
			for _, r := range s.Server.Remotes {
				v.Remotes = append(v.Remotes, Remote{Type: r.Type, URL: r.URL})
			}
			out = append(out, v)
		}
		// Only an empty cursor ends the walk. One that was given before is a Registry that loops, and
		// what was listed so far is not the list: it is never stored as if it were.
		next := list.Metadata.NextCursor
		if next == "" {
			return out, nil
		}
		if seen[next] {
			return nil, fmt.Errorf("page %d: the Registry gave a cursor again: the list is not complete", page)
		}
		seen[next] = true
		cursor = next
	}
}

// getQuiet is get for the long walk, whose errors reach the log of a public run: it says what
// happened (the status, that the answer was not a list) and never what the Registry said or which
// URL, cursor or value was asked.
func (c *Client) getQuiet(ctx context.Context, u string) (*wireList, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, errors.New("the request cannot be made")
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("the request failed (network)")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var l wireList
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&l); err != nil {
		return nil, errors.New("the answer is not a list of servers")
	}
	return &l, nil
}

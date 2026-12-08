package registry

import (
	"context"
	"fmt"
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
		list, err := c.get(ctx, u)
		for attempt := 1; err != nil && attempt < versionAttempts; attempt++ {
			if werr := wait(time.Duration(attempt) * 10 * c.PageDelay); werr != nil {
				return nil, werr
			}
			list, err = c.get(ctx, u)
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
		next := list.Metadata.NextCursor
		if next == "" || next == cursor {
			return out, nil
		}
		cursor = next
	}
}

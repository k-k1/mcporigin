package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/judge"
)

// The server pages' head shards: what the Function in functions/_lib/server-page.js needs to write
// one server's title, tags and summary into the page, without parsing a by-name shard of hundreds
// of kilobytes on every view. They are the website's, not part of the feed.
const (
	headDir       = "server-head" // <3 hex>.json: the first three hex digits of the name's SHA-256
	headShards    = 16 * 16 * 16
	headDescRunes = 160
)

// headServer is one server in a head shard. Its text is the by-name shard's, so redacted already;
// the Function escapes it.
type headServer struct {
	Title string `json:"t,omitempty"`
	// Description is the publisher's, kept only when every judged remote is first-party: the
	// words of a server mcporigin cannot place are not repeated under its address.
	Description string `json:"d,omitempty"`
	Status      string `json:"s,omitempty"` // the Registry's status, when it is not active
	Index       bool   `json:"i,omitempty"` // in the sitemap; any other page is noindex
	// Remotes are the judged remotes, alike ones counted together.
	Remotes []headRemote `json:"r"`
}

type headRemote struct {
	Tier       string              `json:"tier"`
	RelativeTo string              `json:"rel,omitempty"`
	Why        string              `json:"why,omitempty"` // unconfirmedBy
	Facts      feed.CatalogResults `json:"facts"`
	Count      int                 `json:"n"`
}

func headShardOf(name string) string {
	h := sha256.Sum256([]byte(name))
	return hex.EncodeToString(h[:2])[:3]
}

func headOf(s feed.Server, indexed bool) headServer {
	h := headServer{Title: s.Server.Title, Index: indexed, Remotes: []headRemote{}}
	if status := s.Meta.Official.Status; status != "active" {
		h.Status = status
	}
	firstParty := len(s.Meta.Origin.Remotes) > 0
	for _, r := range feed.Catalog(s).Remotes {
		firstParty = firstParty && r.Tier == judge.TierFirstParty
		g := headRemote{Tier: r.Tier, Why: r.UnconfirmedBy, Facts: r.Facts, Count: 1}
		if rel := r.RelativeTo; rel != nil {
			switch {
			case rel.Name != "":
				g.RelativeTo = rel.Name
			case rel.Organisation != "":
				g.RelativeTo = rel.Organisation
			default:
				g.RelativeTo = rel.Domain
			}
		}
		i := slices.IndexFunc(h.Remotes, func(o headRemote) bool {
			o.Count = 1
			return o == g
		})
		if i >= 0 {
			h.Remotes[i].Count++
		} else {
			h.Remotes = append(h.Remotes, g)
		}
	}
	if firstParty {
		h.Description = excerpt(s.Server.Description, headDescRunes)
	}
	return h
}

// excerpt puts text on one line of at most limit runes.
func excerpt(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > limit {
		return strings.TrimSpace(string(r[:limit-1])) + "…"
	}
	return text
}

// shortlisted returns the names in the publication's shortlist, and false when it has none.
func shortlisted(pub string) (map[string]bool, bool, error) {
	raw, err := os.ReadFile(filepath.Join(pub, filepath.FromSlash(feed.ShortlistFile)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var sl feed.Shortlist
	if err := json.Unmarshal(raw, &sl); err != nil {
		return nil, false, fmt.Errorf("%s: %w", feed.ShortlistFile, err)
	}
	names := map[string]bool{}
	for _, s := range sl.Servers {
		names[s.Name] = true
	}
	return names, true, nil
}

// indexable says whether a server's page is for search engines: a server of the shortlist, or,
// in a publication without one, an active server with a remote that is first-party relative to
// an organisation.
func indexable(s feed.Server, listed map[string]bool, hasList bool) bool {
	if hasList {
		return listed[s.Server.Name]
	}
	return s.Meta.Official.Status == "active" && slices.ContainsFunc(s.Meta.Origin.Remotes, func(r feed.RemoteOrigin) bool {
		return r.Tier == judge.TierFirstParty && r.RelativeTo != nil && r.RelativeTo.Organisation != ""
	})
}

// writeHeads writes every head shard under out from the feed's by-name shards and returns how many
// files it wrote and the names to put in the sitemap, sorted. A feed without by-name shards has no
// server pages to write.
func writeHeads(out, pub string, room int) (int, []string, error) {
	byName := filepath.Join(pub, filepath.FromSlash(feed.ByNameDir))
	if _, err := os.Stat(byName); errors.Is(err, fs.ErrNotExist) {
		return 0, nil, nil
	}
	if headShards > room {
		return 0, nil, fmt.Errorf("%w: more than %d files", feed.ErrLimit, feed.MaxFiles)
	}
	listed, hasList, err := shortlisted(pub)
	if err != nil {
		return 0, nil, err
	}
	dir := filepath.Join(out, headDir)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return 0, nil, fmt.Errorf("%s is reserved for the server pages: %w", headDir, err)
	}
	var indexed []string
	// A by-name shard is the first two digits, so it fills the sixteen head shards that begin so.
	for i := range 256 {
		prefix := fmt.Sprintf("%02x", i)
		var shard feed.ShardFile
		if err := readJSON(filepath.Join(byName, prefix+".json"), &shard); err != nil {
			return 0, nil, err
		}
		heads := map[string]map[string]headServer{}
		for j := range 16 {
			heads[fmt.Sprintf("%s%x", prefix, j)] = map[string]headServer{}
		}
		for name, s := range shard.Servers {
			in := heads[headShardOf(name)]
			if s.Server.Name != name || in == nil {
				return 0, nil, fmt.Errorf("%s/%s.json: %q does not belong there", feed.ByNameDir, prefix, name)
			}
			index := indexable(s, listed, hasList)
			if index {
				indexed = append(indexed, name)
			}
			in[name] = headOf(s, index)
		}
		for key, servers := range heads {
			b, err := json.Marshal(map[string]any{"servers": servers})
			if err != nil {
				return 0, nil, err
			}
			if len(b) > feed.MaxFileBytes {
				return 0, nil, fmt.Errorf("%w: %s/%s.json is %d bytes", feed.ErrLimit, headDir, key, len(b))
			}
			if err := os.WriteFile(filepath.Join(dir, key+".json"), b, 0o644); err != nil {
				return 0, nil, err
			}
		}
	}
	slices.Sort(indexed)
	return headShards, indexed, nil
}

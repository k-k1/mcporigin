package feed

import (
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// AtomEntries is how many publications v0/changes.atom keeps, newest first (SPEC.md, Changes).
const AtomEntries = 30

const atomEntryID = "tag:mcporigin.dev,2026:changes/"

// Atom is v0/changes.atom (RFC 4287), as much of it as is written here.
type Atom struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Author  atomAuthor  `xml:"author"`
	Rights  string      `xml:"rights"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
	Href string `xml:"href,attr"`
}

type atomEntry struct {
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Link    atomLink    `xml:"link"`
	Content atomContent `xml:"content"`
}

type atomContent struct {
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

// ParseAtom reads a published changes.atom, to carry its entries on. Only entries of the shape
// written here are taken: of any other, what is not read would be dropped on the way out, and what
// was left need not be a valid feed. origin is where the site is served, as for NextAtom.
func ParseAtom(b []byte, origin string) (*Atom, error) {
	var a Atom
	if err := xml.Unmarshal(b, &a); err != nil {
		return nil, err
	}
	if len(a.Entries) == 0 {
		return nil, errors.New("a feed without entries")
	}
	link := changesLink(origin)
	for _, e := range a.Entries {
		if _, err := time.Parse(time.RFC3339, e.Updated); err != nil || e.ID != atomEntryID+e.Updated ||
			e.Title == "" || e.Link != link || e.Content.Type != "text" || e.Content.Text == "" {
			return nil, fmt.Errorf("an entry that is not one of this feed's (%q)", e.ID)
		}
	}
	return &a, nil
}

func changesLink(origin string) atomLink {
	return atomLink{Rel: "alternate", Type: "application/json", Href: origin + "/" + ChangesFile}
}

// NextAtom is the feed with c's publication in front of prev's entries (prev may be nil), at most
// AtomEntries of them, and this one alone when they would take the file over the host's cap.
// A file over the cap even so is an error (ErrLimit). origin is where the site is served: Atom's
// links are absolute here.
func NextAtom(prev *Atom, c *Changes, origin string) ([]byte, error) {
	changes := changesLink(origin)
	entry := atomEntry{
		ID:      atomEntryID + c.Info.GeneratedAt,
		Title:   entryTitle(c),
		Updated: c.Info.GeneratedAt,
		Link:    changes,
		Content: atomContent{Type: "text", Text: entryText(c)},
	}
	a := Atom{
		ID:      "tag:mcporigin.dev,2026:changes",
		Title:   "mcporigin: what changed in each publication",
		Updated: c.Info.GeneratedAt,
		Author:  atomAuthor{Name: "mcporigin"},
		Rights:  c.Info.License,
		Links:   []atomLink{{Rel: "self", Type: "application/atom+xml", Href: origin + "/" + AtomFile}, changes},
		Entries: []atomEntry{entry},
	}
	if prev != nil {
		for _, e := range prev.Entries {
			if e.ID != entry.ID {
				a.Entries = append(a.Entries, e)
			}
		}
	}
	a.Entries = a.Entries[:min(len(a.Entries), AtomEntries)]
	encode := func() ([]byte, error) {
		b, err := xml.MarshalIndent(a, "", "  ")
		return slices.Concat([]byte(xml.Header), b, []byte("\n")), err
	}
	b, err := encode()
	// Escaping can make what was read within the cap larger than it.
	if err == nil && len(b) > MaxFileBytes {
		a.Entries = a.Entries[:1]
		b, err = encode()
	}
	if err == nil && len(b) > MaxFileBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes with one entry", ErrLimit, AtomFile, len(b))
	}
	return b, err
}

func entryTitle(c *Changes) string {
	t := c.Info.GeneratedAt + ": "
	s := c.Summary
	if s == nil {
		return t + "no comparison was made"
	}
	t += fmt.Sprintf("%d changed, %d added, %d removed", s.Changed, s.Added, s.Removed)
	if *c.Info.SpecVersionChanged || *c.Info.OverlayChanged {
		t += " (rules or overlay changed)"
	}
	return t
}

func entryText(c *Changes) string {
	var b strings.Builder
	s := c.Summary
	if s == nil {
		fmt.Fprintf(&b, "The publication of %s was not compared with the one before (%s). This does not mean nothing changed.\n",
			c.Info.GeneratedAt, c.Info.NotComparedReason)
		return b.String()
	}
	fmt.Fprintf(&b, "Remotes in the publication of %s that differ from the one of %s:\n", c.Info.GeneratedAt, c.Info.Previous.GeneratedAt)
	fmt.Fprintf(&b, "%d changed, %d added, %d removed.\n", s.Changed, s.Added, s.Removed)
	for _, m := range s.Tiers {
		switch {
		case m.From == "":
			fmt.Fprintf(&b, "added as %s: %d\n", m.To, m.Remotes)
		case m.To == "":
			fmt.Fprintf(&b, "removed, was %s: %d\n", m.From, m.Remotes)
		case m.From == m.To:
			fmt.Fprintf(&b, "still %s, for another reason or relative to another party: %d\n", m.From, m.Remotes)
		default:
			fmt.Fprintf(&b, "%s to %s: %d\n", m.From, m.To, m.Remotes)
		}
	}
	if *c.Info.SpecVersionChanged {
		fmt.Fprintf(&b, "The spec version changed (%s to %s): a change can come from the rules.\n", c.Info.Previous.SpecVersion, c.Info.SpecVersion)
	}
	if *c.Info.OverlayChanged {
		b.WriteString("The overlay changed: a change can come from it.\n")
	}
	fmt.Fprintf(&b, "changes.json holds the latest publication's rows only; this entry's are there while its info.generatedAt is %s.\n", c.Info.GeneratedAt)
	if c.Info.RowsOmitted != "" {
		b.WriteString("There were too many rows to publish: changes.json has the counts only.\n")
	}
	return b.String()
}

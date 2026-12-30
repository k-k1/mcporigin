// Package approvals keeps mcporigin's approvals in the Eclipse AI Registry in step with its
// judgements (SPEC.md, Approvals): it decides which servers to approve, which approvals to withdraw
// and which to date again. It decides only; the command reads and writes.
package approvals

import (
	"cmp"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/registry"
)

// MaxReadAge is how old the reading behind an approval may be.
const MaxReadAge = feed.ShortlistMaxReadAge

// UnsettledReadings is how many readings in a row may leave a remote unconfirmed before its
// server's approval is withdrawn.
const UnsettledReadings = 3

// Approval is one approval file, mcp/<File(ServerID)>.
type Approval struct {
	ServerID string `json:"serverId"`
	Date     string `json:"date"`
	Version  string `json:"version"`
	// RelativeTo is what the server's remotes are first-party relative to, for the person who
	// reviews an addition. It is not in the file.
	RelativeTo string `json:"-"`
}

// File is the name of a server's approval file.
func File(serverID string) string { return strings.ReplaceAll(serverID, "/", "--") + ".json" }

// Verdict is what the evidence says about approving a server.
type Verdict int

const (
	// Holds: every remote is first-party and there is nothing else to check.
	Holds Verdict = iota
	// Fails: the evidence is against it, or does not cover the whole server.
	Fails
	// Unsettled: a remote could not be confirmed by its last reading, which another may mend.
	Unsettled
	// Review: the Registry's status needs a person's decision.
	Review
	// Wait: the publication and the Registry do not describe the same version; the next one will.
	Wait
)

// Assessment is a verdict with its reason. Unsettled names what was not confirmed: each remote's URL
// with the reading, or the publication when there is none, that did not confirm it.
type Assessment struct {
	Verdict   Verdict
	Reason    string
	Unsettled map[string]string
}

// Assess judges one server from its latest Registry version, nil when it has none, and its entry in
// the publication made at generatedAt, nil when it has none. The overlay says on which hosts the path
// names an account.
func Assess(ov *overlay.Overlay, latest *registry.Detail, judged *feed.CatalogServer, generatedAt time.Time) Assessment {
	fails := func(format string, a ...any) Assessment {
		return Assessment{Verdict: Fails, Reason: fmt.Sprintf(format, a...)}
	}
	wait := func(reason string) Assessment { return Assessment{Verdict: Wait, Reason: reason} }
	switch {
	case latest == nil:
		return fails("it is not in the Registry")
	case latest.Status == "deleted":
		return fails("it is deleted in the Registry")
	case latest.Packages > 0:
		return fails("version %s has a local package, which mcporigin does not check", latest.Version)
	case len(latest.Remotes) == 0:
		return fails("version %s has no remote", latest.Version)
	}
	// Who operates a URL depends on its host and not on the transport, so a remote of another type is
	// covered by a judged one at the same URL or on the same origin. That one has to be first-party,
	// as every judged remote has to, below.
	covered := map[string]bool{}
	for _, r := range latest.Remotes {
		if r.Type == "streamable-http" {
			covered[r.URL] = true
			if o := origin(ov, r.URL); o != "" {
				covered[o] = true
			}
		}
	}
	for _, r := range latest.Remotes {
		if !covered[r.URL] && !covered[origin(ov, r.URL)] {
			return fails("version %s has a remote of type %s, which mcporigin does not judge, and no judged one covers it: %s", latest.Version, r.Type, feed.RedactURL(r.URL))
		}
	}

	if judged == nil {
		return wait("the publication does not have it yet")
	}
	if judged.Version != latest.Version || judged.Status != latest.Status {
		return wait(fmt.Sprintf("the publication has version %s (%s), the Registry %s (%s)", judged.Version, judged.Status, latest.Version, latest.Status))
	}
	byIndex := map[int]feed.CatalogRemote{}
	for _, r := range judged.Remotes {
		byIndex[r.Index] = r
	}
	var remotes []feed.CatalogRemote
	for i, r := range latest.Remotes {
		if r.Type != "streamable-http" {
			continue
		}
		j, ok := byIndex[i]
		if !ok || j.URL != feed.RedactURL(r.URL) {
			return wait("the publication has other remotes for this version")
		}
		remotes = append(remotes, j)
	}
	if len(remotes) != len(judged.Remotes) {
		return wait("the publication has other remotes for this version")
	}

	for _, r := range remotes {
		if r.Tier == judge.TierWarning || r.Tier == judge.TierThirdParty {
			return fails("%s is %s", r.URL, because(r))
		}
	}
	if latest.Status != "active" {
		return Assessment{Verdict: Review, Reason: "it is " + latest.Status + " in the Registry"}
	}
	unsettled := map[string]string{}
	for _, r := range remotes {
		switch {
		case r.Tier == judge.TierFirstParty:
			at, err := time.Parse(time.RFC3339, r.ReadAt)
			if err != nil || generatedAt.Sub(at) > MaxReadAge {
				return fails("%s has no reading from the last %d days", r.URL, int(MaxReadAge.Hours()/24))
			}
		case r.Tier == judge.TierUnconfirmed && (r.UnconfirmedBy == judge.UnconfirmedIssuerUnknown || r.UnconfirmedBy == judge.UnconfirmedNotRead):
			unsettled[r.URL] = cmp.Or(r.ReadAt, generatedAt.UTC().Format(time.RFC3339))
		default:
			// The name no longer binds the URL, which another reading does not change.
			return fails("%s is %s", r.URL, because(r))
		}
	}
	if len(unsettled) > 0 {
		urls := slices.Sorted(maps.Keys(unsettled))
		return Assessment{Verdict: Unsettled, Unsettled: unsettled, Reason: "not confirmed by the last reading: " + strings.Join(urls, ", ")}
	}
	return Assessment{Verdict: Holds}
}

// origin is raw's host and port, when they alone say who operates it, and "" otherwise: raw is not a
// plain https URL, has a variable, or is on a host where the path names an account. A host in another
// spelling (internationalised, with a root dot) is not looked into.
func origin(ov *overlay.Overlay, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.Contains(raw, "{") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(host, ".") || strings.ContainsFunc(host, func(r rune) bool { return r > 0x7f }) || ov.SharesHost(host) {
		return ""
	}
	return host + ":" + cmp.Or(u.Port(), "443")
}

// unread returns the URLs of d that no reading is of: those of another type at a URL of their own.
func unread(d *registry.Detail) []string {
	read := map[string]bool{}
	for _, r := range d.Remotes {
		if r.Type == "streamable-http" {
			read[r.URL] = true
		}
	}
	var out []string
	for _, r := range d.Remotes {
		if !read[r.URL] {
			out = append(out, r.URL)
		}
	}
	return out
}

func because(r feed.CatalogRemote) string {
	if why := cmp.Or(r.WarningBy, r.UnconfirmedBy); why != "" {
		return r.Tier + " (" + why + ")"
	}
	return r.Tier
}

// State counts, for each approved server and each of its unconfirmed remotes, the readings in a row
// that did not confirm it. It is kept between runs.
type State map[string]map[string]Unconfirmed

// Unconfirmed is how many readings in a row did not confirm a remote, and the last of them.
type Unconfirmed struct {
	Readings int    `json:"readings"`
	Last     string `json:"last"`
}

// next counts a's readings on top of what was counted before, one reading once however many
// publications repeat it, and returns the largest count.
func next(before map[string]Unconfirmed, a Assessment) (map[string]Unconfirmed, int) {
	out, most := map[string]Unconfirmed{}, 0
	for url, reading := range a.Unsettled {
		u := before[url]
		if u.Last != reading {
			u = Unconfirmed{Readings: u.Readings + 1, Last: reading}
		}
		out[url] = u
		most = max(most, u.Readings)
	}
	return out, most
}

// Item is one server of a plan and why it is there.
type Item struct {
	Name   string
	Reason string
}

// Plan is what to do with the approvals, each list sorted by name.
type Plan struct {
	Add      []Approval
	Rewrite  []Approval
	Withdraw []Item
	// Watch are approvals that stay for now: unsettled ones and those that wait.
	Watch []Item
	// Decide are approvals a person has to decide about.
	Decide []Item
	// Held are shortlisted servers that are not approved, and why.
	Held []Item
	// Unread are, for each server of Add, the URLs that only their origin covers (SPEC.md,
	// Approvals), for the person who reviews it.
	Unread map[string][]string
	State  State
}

// Input is what a plan is made from.
type Input struct {
	Overlay     *overlay.Overlay
	Publication *feed.Publication
	// Shortlist names the servers to approve when their evidence holds.
	Shortlist []string
	Approved  []Approval
	State     State
	// Withdraw names approvals a person decided to withdraw.
	Withdraw []string
	// Date is the date of new approvals.
	Date string
	// Detail reads a server version from the Registry, nil when it has none.
	Detail func(name, version string) (*registry.Detail, error)
}

// Make compares the approvals with the evidence. An error means that some of it could not be read,
// and that nothing may be concluded.
func Make(in Input) (*Plan, error) {
	generatedAt, err := time.Parse(time.RFC3339, in.Publication.Info.GeneratedAt)
	if err != nil {
		return nil, err
	}
	judged := map[string]*feed.CatalogServer{}
	for i := range in.Publication.Servers {
		judged[in.Publication.Servers[i].Name] = &in.Publication.Servers[i]
	}
	assess := func(name string) (*registry.Detail, Assessment, error) {
		latest, err := in.Detail(name, registry.Latest)
		if err != nil {
			return nil, Assessment{}, err
		}
		return latest, Assess(in.Overlay, latest, judged[name], generatedAt), nil
	}

	p := &Plan{Unread: map[string][]string{}, State: State{}}
	approved := map[string]bool{}
	for _, a := range in.Approved {
		approved[a.ServerID] = true
	}
	for _, name := range in.Withdraw {
		if !approved[name] {
			return nil, fmt.Errorf("%s is not approved, so it cannot be withdrawn", name)
		}
	}
	for _, a := range in.Approved {
		name := a.ServerID
		if slices.Contains(in.Withdraw, name) {
			p.Withdraw = append(p.Withdraw, Item{name, "a person decided it"})
			continue
		}
		latest, as, err := assess(name)
		if err != nil {
			return nil, err
		}
		switch as.Verdict {
		case Fails:
			p.Withdraw = append(p.Withdraw, Item{name, as.Reason})
		case Unsettled:
			// The count stays with a withdrawal too: a plan only proposes it, and the next one must
			// propose it again while the approval is there.
			state, readings := next(in.State[name], as)
			p.State[name] = state
			if readings >= UnsettledReadings {
				p.Withdraw = append(p.Withdraw, Item{name, fmt.Sprintf("%d readings in a row: %s", readings, as.Reason)})
				continue
			}
			p.Watch = append(p.Watch, Item{name, fmt.Sprintf("%d of %d readings: %s", readings, UnsettledReadings, as.Reason)})
		case Wait:
			// Nothing was learnt, so what was counted stays.
			if s := in.State[name]; len(s) > 0 {
				p.State[name] = s
			}
			p.Watch = append(p.Watch, Item{name, as.Reason})
		case Review:
			p.Decide = append(p.Decide, Item{name, as.Reason})
		case Holds:
			if a.Version == latest.Version {
				continue
			}
			before, err := in.Detail(name, a.Version)
			if err != nil {
				return nil, err
			}
			if before == nil || !slices.Equal(urls(before), urls(latest)) {
				p.Rewrite = append(p.Rewrite, Approval{ServerID: name, Date: in.Date, Version: latest.Version})
			}
		}
	}
	for _, name := range in.Shortlist {
		if approved[name] {
			continue
		}
		latest, as, err := assess(name)
		if err != nil {
			return nil, err
		}
		if as.Verdict == Holds {
			p.Add = append(p.Add, Approval{ServerID: name, Date: in.Date, Version: latest.Version, RelativeTo: relativeTo(judged[name])})
			if u := unread(latest); len(u) > 0 {
				p.Unread[name] = u
			}
		} else {
			p.Held = append(p.Held, Item{name, as.Reason})
		}
	}
	for _, l := range [][]Approval{p.Add, p.Rewrite} {
		slices.SortFunc(l, func(a, b Approval) int { return strings.Compare(a.ServerID, b.ServerID) })
	}
	for _, l := range [][]Item{p.Withdraw, p.Watch, p.Decide, p.Held} {
		slices.SortFunc(l, func(a, b Item) int { return strings.Compare(a.Name, b.Name) })
	}
	return p, nil
}

func relativeTo(s *feed.CatalogServer) string {
	var out []string
	for _, r := range s.Remotes {
		if r.RelativeTo != nil {
			out = append(out, cmp.Or(r.RelativeTo.Name, r.RelativeTo.Domain))
		}
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), ", ")
}

func urls(d *registry.Detail) []string {
	var out []string
	for _, r := range d.Remotes {
		out = append(out, r.URL)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// WithdrawLimit is how many approvals of n may be withdrawn at once without a person allowing more:
// 10, or a tenth of them if that is more. A mistake of ours would withdraw many.
func WithdrawLimit(n int) int { return max(10, n/10) }

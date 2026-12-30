package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/approvals"
	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/registry"
)

// approvalsOrg is mcporigin's organization id in the AI Registry. A checkout of another
// organization's repository is refused: its approvals are not ours to withdraw.
const approvalsOrg = "mcporigin"

// maxPublicationAge is how old the publication may be for approvals to be decided from it.
const maxPublicationAge = 3 * 24 * time.Hour

// registryDelay spaces the requests to the Registry, a shared public service. Tests shorten it.
var registryDelay = 200 * time.Millisecond

// A server's name as the Registry has it. It becomes a file name, so nothing else is accepted.
var serverName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9._-]+$`)

// runApprovals compares the approvals of a checkout of mcporigin's AI Registry repository with the
// publication and the Registry (SPEC.md, Approvals), says what to change, and changes it with
// --write. When something cannot be read, or too much would be withdrawn, it changes nothing.
func runApprovals(ctx context.Context, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("approvals", flag.ExitOnError)
	repo := fl.String("repo", "", "checkout of the organization repository (required)")
	from := fl.String("feed", siteOrigin, "the publication: where it is served, or the directory publish wrote")
	base := fl.String("registry", registry.DefaultBaseURL, "registry base URL")
	ovPath := fl.String("overlay", "overlay/organisations.json", "overlay file")
	statePath := fl.String("state", "", "file that keeps the counts of unsettled readings between runs")
	reportPath := fl.String("report", "", "file to write what needs a person to, one line for each approval to withdraw or decide about")
	write := fl.Bool("write", false, "change the approval files: withdraw and date again, and add with --add")
	add := fl.Bool("add", false, "with --write, also add approvals; look at the list first")
	var withdraw []string
	fl.Func("withdraw", "withdraw the approval of this server, as a person decided (repeatable)", func(s string) error {
		if !slices.Contains(withdraw, s) {
			withdraw = append(withdraw, s)
		}
		return nil
	})
	limit := fl.Int("max-withdraw", 0, "how many approvals may be withdrawn at once (default: 10, or a tenth of them if that is more)")
	_ = fl.Parse(args)
	if *repo == "" {
		return errors.New("approvals: --repo is required")
	}

	ov, err := overlay.Load(*ovPath)
	if err != nil {
		return fmt.Errorf("approvals: %w", err)
	}
	approved, err := readApprovals(*repo)
	if err != nil {
		return fmt.Errorf("approvals: %w", err)
	}
	state, err := readApprovalState(*statePath)
	if err != nil {
		return fmt.Errorf("approvals: %w", err)
	}
	pub, shortlist, err := readJudged(ctx, *from)
	if err != nil {
		return fmt.Errorf("approvals: the publication: %w", err)
	}
	now := time.Now().UTC()
	if at, err := time.Parse(time.RFC3339, pub.Info.GeneratedAt); err != nil || now.Sub(at) > maxPublicationAge {
		return fmt.Errorf("approvals: the publication is of %s, too old to decide from", pub.Info.GeneratedAt)
	}

	client := &registry.Client{BaseURL: *base, HTTP: &http.Client{Timeout: 30 * time.Second}, UserAgent: userAgent}
	plan, err := approvals.Make(approvals.Input{
		Overlay: ov, Publication: pub, Shortlist: shortlist, Approved: approved, State: state, Withdraw: withdraw,
		Date: now.Format(time.DateOnly),
		Detail: func(name, version string) (d *registry.Detail, err error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(registryDelay):
			}
			err = withRetries(ctx, func() (bool, error) {
				d, err = client.Detail(ctx, name, version)
				return true, err
			})
			return d, err
		},
	})
	if err != nil {
		return fmt.Errorf("approvals: %w", err)
	}
	for _, a := range slices.Concat(plan.Add, plan.Rewrite) {
		if !serverName.MatchString(a.ServerID) {
			return fmt.Errorf("approvals: %q cannot name an approval file", a.ServerID)
		}
	}

	printPlan(out, pub, len(approved), plan)
	most := *limit
	if most <= 0 {
		most = approvals.WithdrawLimit(len(approved))
	}
	if n := len(plan.Withdraw) - len(withdraw); n > most {
		return fmt.Errorf("approvals: %d approvals would be withdrawn, more than %d: nothing was changed. If they are right, allow them with --max-withdraw", n, most)
	}
	if *write {
		if err := writeApprovals(*repo, plan, *add); err != nil {
			return fmt.Errorf("approvals: %w", err)
		}
		for _, i := range plan.Withdraw {
			delete(plan.State, i.Name)
		}
	}
	if *reportPath != "" {
		if err := writeFile(*reportPath, []byte(approvalsReport(plan))); err != nil {
			return fmt.Errorf("approvals: %w", err)
		}
	}
	if *statePath != "" {
		if err := writeJSON(*statePath, plan.State); err != nil {
			return fmt.Errorf("approvals: %w", err)
		}
	}
	return nil
}

// readApprovals reads the approval files. A file with other fields than ours is refused rather than
// rewritten without them.
func readApprovals(repo string) ([]approvals.Approval, error) {
	b, err := os.ReadFile(filepath.Join(repo, "organization.json"))
	if err != nil {
		return nil, err
	}
	var org struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(b, &org); err != nil {
		return nil, fmt.Errorf("organization.json: %w", err)
	}
	if org.ID != approvalsOrg {
		return nil, fmt.Errorf("%s is the repository of %q, not of %q", repo, org.ID, approvalsOrg)
	}
	files, err := os.ReadDir(filepath.Join(repo, "mcp"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []approvals.Approval
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(repo, "mcp", f.Name()))
		if err != nil {
			return nil, err
		}
		var a approvals.Approval
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if err := d.Decode(&a); err != nil {
			return nil, fmt.Errorf("mcp/%s: %w", f.Name(), err)
		}
		if a.Version == "" || !serverName.MatchString(a.ServerID) || approvals.File(a.ServerID) != f.Name() {
			return nil, fmt.Errorf("mcp/%s: it has no version, or its serverId is not the one it is named for", f.Name())
		}
		out = append(out, a)
	}
	return out, nil
}

// readApprovalState reads the counts, none when there is no file yet.
func readApprovalState(path string) (approvals.State, error) {
	if path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s approvals.State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// readJudged reads the publication's catalog and the names of its shortlist, none when it has no
// shortlist (SPEC.md, Shortlist).
func readJudged(ctx context.Context, from string) (pub *feed.Publication, shortlist []string, err error) {
	get := func(path string) ([]byte, error) { return os.ReadFile(filepath.Join(from, filepath.FromSlash(path))) }
	if strings.HasPrefix(from, "https://") || strings.HasPrefix(from, "http://") {
		client := &http.Client{
			Timeout:       60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		get = func(path string) ([]byte, error) {
			return fetchLive(ctx, client, strings.TrimRight(from, "/")+path)
		}
	}
	err = withRetries(ctx, func() (bool, error) {
		shortlist = nil
		if pub, err = feed.ReadPublication(get); err != nil {
			return errors.Is(err, feed.ErrMixed), err
		}
		if pub.Info.Shortlist == nil {
			return false, nil
		}
		b, err := get("/" + feed.ShortlistFile)
		if err != nil {
			return false, err
		}
		var sl feed.Shortlist
		if err := json.Unmarshal(b, &sl); err != nil {
			return false, fmt.Errorf("%s: %w", feed.ShortlistFile, err)
		}
		if sl.Info.GeneratedAt != pub.Info.GeneratedAt {
			return true, fmt.Errorf("%w: %s is of %s", feed.ErrMixed, feed.ShortlistFile, sl.Info.GeneratedAt)
		}
		if len(sl.Servers) != pub.Info.Shortlist.Servers {
			return false, fmt.Errorf("%s holds %d servers, origin.json says %d", feed.ShortlistFile, len(sl.Servers), pub.Info.Shortlist.Servers)
		}
		for _, s := range sl.Servers {
			shortlist = append(shortlist, s.Name)
		}
		return false, nil
	})
	return pub, shortlist, err
}

func printPlan(w io.Writer, pub *feed.Publication, approved int, p *approvals.Plan) {
	fmt.Fprintf(w, "Publication of %s, %d approvals.\n", pub.Info.GeneratedAt, approved)
	if pub.Info.Shortlist == nil {
		fmt.Fprintln(w, "It has no shortlist, so nothing is added.")
	}
	files := func(title string, l []approvals.Approval) {
		fmt.Fprintf(w, "\n%s: %d\n", title, len(l))
		for _, a := range l {
			fmt.Fprintf(w, "  %s %s", a.ServerID, a.Version)
			if a.RelativeTo != "" {
				fmt.Fprintf(w, " (relative to %s)", a.RelativeTo)
			}
			fmt.Fprintln(w)
			for _, u := range p.Unread[a.ServerID] {
				fmt.Fprintf(w, "    not read, covered by its origin: %s\n", feed.RedactURL(u))
			}
		}
	}
	items := func(title string, l []approvals.Item) {
		fmt.Fprintf(w, "\n%s: %d\n", title, len(l))
		for _, i := range l {
			fmt.Fprintf(w, "  %s: %s\n", i.Name, i.Reason)
		}
	}
	items("Withdraw", p.Withdraw)
	items("Decide (withdraw with --withdraw)", p.Decide)
	items("Keep for now", p.Watch)
	files("Date again, its remotes changed", p.Rewrite)
	files("Add (with --write --add)", p.Add)
	items("Not approved, though shortlisted", p.Held)
}

// approvalsReport is what the daily job opens an issue about: "withdraw <server>: <reason>" and
// "decide <server>: <reason>", a line each, and nothing when no approval needs a person. Reasons quote
// what publishers wrote, so each is kept to its line and out of the code block it is shown in.
func approvalsReport(p *approvals.Plan) string {
	var b strings.Builder
	for _, l := range []struct {
		what  string
		items []approvals.Item
	}{{"withdraw", p.Withdraw}, {"decide", p.Decide}} {
		for _, i := range l.items {
			reason := strings.ReplaceAll(strings.Join(strings.Fields(i.Reason), " "), "`", "'")
			fmt.Fprintf(&b, "%s %s: %s\n", l.what, i.Name, reason)
		}
	}
	return b.String()
}

func writeApprovals(repo string, p *approvals.Plan, add bool) error {
	for _, i := range p.Withdraw {
		if err := os.Remove(filepath.Join(repo, "mcp", approvals.File(i.Name))); err != nil {
			return err
		}
	}
	files := p.Rewrite
	if add {
		files = slices.Concat(p.Rewrite, p.Add)
	}
	for _, a := range files {
		b, err := json.MarshalIndent(a, "", "  ")
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(repo, "mcp", approvals.File(a.ServerID)), append(b, '\n')); err != nil {
			return err
		}
	}
	return nil
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
)

// githubMaxFailures is how many requests in a row may fail before the rest are not sent: GitHub is
// down, or refuses us, and asking on would only make that worse.
const githubMaxFailures = 3

// runAccounts asks GitHub which of the accounts publish found are verified organisations and writes
// those, for a reviewer (SPEC.md, Shortlist, GitHub account candidates).
func runAccounts(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("accounts", flag.ExitOnError)
	in := fs.String("in", "data/github-accounts.json", "accounts to ask about, from publish")
	out := fs.String("out", "data/account-candidates.json", "where to write the verified organisations among them")
	api := fs.String("api", "https://api.github.com", "GitHub API base URL")
	_ = fs.Parse(args)

	var pool feed.AccountCandidates
	if err := readJSON(*in, &pool); err != nil {
		return err
	}
	g := &githubOrgs{
		base:  strings.TrimSuffix(*api, "/"),
		http:  &http.Client{Timeout: 20 * time.Second},
		token: os.Getenv("GITHUB_TOKEN"),
		delay: 50 * time.Millisecond,
	}
	got, err := verifiedAccounts(ctx, g, pool, os.Stderr)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "accounts: asked GitHub about %d accounts: %d organisations, %d of them verified, %d without an answer\n",
		got.GitHub.Accounts, got.GitHub.Organisations, len(got.Accounts), got.GitHub.Unanswered)
	return writeJSON(*out, got)
}

// verifiedAccounts returns pool with only its verified organisations, in the same order. An account
// GitHub gave no answer about is counted, never dropped in silence and never taken for either.
func verifiedAccounts(ctx context.Context, g *githubOrgs, pool feed.AccountCandidates, warn io.Writer) (feed.AccountCandidates, error) {
	n := &feed.GitHubAnswers{Accounts: len(pool.Accounts)}
	out := feed.AccountCandidates{Prominence: pool.Prominence, GitHub: n, Accounts: []feed.AccountCandidate{}}
	failures := 0
	for i, a := range pool.Accounts {
		if i > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(g.delay):
			}
		}
		org, verified, err := g.verified(ctx, a.Account)
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if err != nil {
			n.Unanswered++
			failures++
			fmt.Fprintf(warn, "accounts: warning: %s: %v\n", a.Account, err)
			if errors.Is(err, errGitHubRefused) || failures == githubMaxFailures {
				rest := len(pool.Accounts) - i - 1
				n.Unanswered += rest
				fmt.Fprintf(warn, "accounts: warning: stopped asking; %d accounts not asked about\n", rest)
				break
			}
			continue
		}
		failures = 0
		if !org {
			n.NotOrganisations++
			continue
		}
		n.Organisations++
		if verified {
			out.Accounts = append(out.Accounts, a)
		}
	}
	return out, nil
}

// errGitHubRefused is an answer that the next request would get too: a bad token or a rate limit.
var errGitHubRefused = errors.New("GitHub refused the request")

type githubOrgs struct {
	base  string
	http  *http.Client
	token string
	delay time.Duration
}

// verified says whether account is an organisation, and whether GitHub marks it as verified. The
// mark says that the organisation proved control of a domain, not of which one.
func (g *githubOrgs) verified(ctx context.Context, account string) (org, verified bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.base+"/orgs/"+url.PathEscape(account), nil)
	if err != nil {
		return false, false, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent)
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	res, err := g.http.Do(req)
	if err != nil {
		return false, false, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound: // a personal account, or none
		return false, false, nil
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		return false, false, fmt.Errorf("%w: %s", errGitHubRefused, res.Status)
	default:
		return false, false, fmt.Errorf("GitHub answered %s", res.Status)
	}
	var o struct {
		Login    string `json:"login"`
		Verified *bool  `json:"is_verified"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&o); err != nil {
		return false, false, fmt.Errorf("GitHub's answer: %w", err)
	}
	// GitHub redirects a renamed account's old name to the new one, but the old name is free to
	// take: what holds for the new name says nothing of who publishes under the old.
	if !strings.EqualFold(o.Login, account) {
		return false, false, nil
	}
	if o.Verified == nil {
		return false, false, errors.New("GitHub's answer has no is_verified")
	}
	return true, *o.Verified, nil
}

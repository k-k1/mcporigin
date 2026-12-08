package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const pagesAPI = "https://api.cloudflare.com/client/v4"

type pagesDeployment struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Environment string `json:"environment"`
	LatestStage struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"latest_stage"`
}

// productionDeployment asks the host which deployment production serves and returns its own URL,
// which holds that deployment's files whatever the custom domain still has cached. Anything short
// of one settled, successful production deployment is an error. The token goes to the API only.
func productionDeployment(ctx context.Context, client *http.Client, api, account, token, project string) (string, error) {
	if account == "" || token == "" {
		return "", fmt.Errorf("CLOUDFLARE_ACCOUNT_ID and CLOUDFLARE_API_TOKEN are needed to ask for the project %s", project)
	}
	var body struct {
		Success bool `json:"success"`
		Result  struct {
			Subdomain string           `json:"subdomain"`
			Canonical *pagesDeployment `json:"canonical_deployment"`
			Latest    *pagesDeployment `json:"latest_deployment"`
		} `json:"result"`
	}
	endpoint := api + "/accounts/" + url.PathEscape(account) + "/pages/projects/" + url.PathEscape(project)
	err := withRetries(ctx, func() (bool, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return false, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("User-Agent", userAgent)
		res, err := client.Do(req)
		if err != nil {
			return true, fmt.Errorf("the Pages API: %w", err)
		}
		defer res.Body.Close()
		// Neither the URL, which names the account, nor the body is repeated in an error.
		if res.StatusCode != http.StatusOK {
			return res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests, fmt.Errorf("the Pages API: HTTP %d", res.StatusCode)
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&body); err != nil {
			return true, fmt.Errorf("the Pages API: %w", err)
		}
		return false, nil
	})
	if err != nil {
		return "", err
	}
	r := body.Result
	c := r.Canonical
	switch {
	case !body.Success || c == nil:
		return "", fmt.Errorf("the Pages API names no production deployment of %s", project)
	case c.Environment != "production" || c.LatestStage.Name != "deploy" || c.LatestStage.Status != "success":
		return "", fmt.Errorf("the production deployment of %s is not a successful one (%s %s %s)", project, c.Environment, c.LatestStage.Name, c.LatestStage.Status)
	}
	if l := r.Latest; l != nil && l.ID != c.ID && l.Environment == "production" {
		switch l.LatestStage.Status {
		case "success", "failure", "canceled":
		default:
			return "", fmt.Errorf("another production deployment of %s is still under way", project)
		}
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(r.Subdomain, ".pages.dev") || !strings.HasSuffix(u.Host, "."+r.Subdomain) {
		return "", fmt.Errorf("the production deployment of %s has an unexpected URL %q", project, c.URL)
	}
	return "https://" + u.Host, nil
}

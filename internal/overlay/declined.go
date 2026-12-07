package overlay

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Declined is a reviewed overlay candidate that is not an organisation (overlay/declined.json). It
// is no input to any fact, which is why it is not part of organisations.json, whose hash the feed
// states: it only keeps the domain out of the candidates.
type Declined struct {
	Domain string `json:"domain"`
	Date   string `json:"date"`
	Reason string `json:"reason"`
}

// LoadDeclined reads the declined list. An entry that could never match a candidate (not a
// registrable domain), that says nothing about why, or that contradicts ov is an error.
func LoadDeclined(path string, ov *Overlay) ([]Declined, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Declined []Declined `json:"declined"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, d := range f.Declined {
		reg, err := publicsuffix.EffectiveTLDPlusOne(d.Domain)
		switch {
		case err != nil || reg != d.Domain || d.Domain != strings.ToLower(d.Domain):
			return nil, fmt.Errorf("%s: %q is not a registrable domain in lower case", path, d.Domain)
		case seen[d.Domain]:
			return nil, fmt.Errorf("%s: %s is listed twice", path, d.Domain)
		case strings.TrimSpace(d.Reason) == "" || strings.ContainsAny(d.Reason, "\r\n"):
			return nil, fmt.Errorf("%s: %s needs a reason of one line", path, d.Domain)
		}
		if _, err := time.Parse(time.DateOnly, d.Date); err != nil {
			return nil, fmt.Errorf("%s: %s: date %q is not YYYY-MM-DD", path, d.Domain, d.Date)
		}
		if org := ov.ByDomain(d.Domain); org != nil {
			return nil, fmt.Errorf("%s: %s is declined and listed under organisation %s", path, d.Domain, org.ID)
		}
		seen[d.Domain] = true
	}
	return f.Declined, nil
}

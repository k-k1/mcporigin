package overlay

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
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

// declinedDomain is the schema's pattern for a domain.
var declinedDomain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9-]{2,}$`)

// LoadDeclined reads the declined list. A file that schema/declined.schema.json rejects, and an
// entry that could never match a candidate (not a registrable domain) or that contradicts ov, is an
// error.
func LoadDeclined(path string, ov *Overlay) ([]Declined, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	entries, err := parseDeclined(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, d := range entries {
		reg, err := publicsuffix.EffectiveTLDPlusOne(d.Domain)
		switch {
		case err != nil || reg != d.Domain || !declinedDomain.MatchString(d.Domain):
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
	return entries, nil
}

// parseDeclined checks the file's shape as the schema does. Decoding into a struct would not: it
// matches keys whatever their case, ignores unknown ones and takes a missing or null list as empty,
// so that a misspelt key would silently decline nothing.
func parseDeclined(b []byte) ([]Declined, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return nil, err
	}
	for k, v := range top {
		switch k {
		case "declined":
		case "$schema":
			if err := jsonString(v, new(string)); err != nil {
				return nil, fmt.Errorf("$schema: %w", err)
			}
		default:
			return nil, fmt.Errorf("unknown key %q", k)
		}
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(top["declined"], &items); err != nil || items == nil {
		return nil, errors.New(`"declined" must be an array of objects`)
	}
	out := make([]Declined, len(items))
	for i, item := range items {
		fields := map[string]*string{"domain": &out[i].Domain, "date": &out[i].Date, "reason": &out[i].Reason}
		for k := range item {
			if fields[k] == nil {
				return nil, fmt.Errorf("entry %d: unknown key %q", i+1, k)
			}
		}
		for k, dst := range fields {
			if err := jsonString(item[k], dst); err != nil {
				return nil, fmt.Errorf("entry %d: %s: %w", i+1, k, err)
			}
		}
	}
	return out, nil
}

// jsonString decodes a value that must be there and be a string: not null, which decodes as "".
func jsonString(v json.RawMessage, dst *string) error {
	var s *string
	if err := json.Unmarshal(v, &s); err != nil || s == nil {
		return errors.New("must be a string")
	}
	*dst = *s
	return nil
}

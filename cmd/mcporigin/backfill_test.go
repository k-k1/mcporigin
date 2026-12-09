package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The committed backfill is published as it is, so it has to be made by the rules it is published
// with. This fails on a change of specVersion or of the overlay until the file is made again.
func TestCommittedBackfillFollowsTheRules(t *testing.T) {
	if err := checkBackfill("../../history/backfill.json", "../../overlay/organisations.json"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckBackfillRefusesOtherRules(t *testing.T) {
	dir := t.TempDir()
	ov := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(ov, []byte(`{"changed":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	err := checkBackfill("../../history/backfill.json", ov)
	if err == nil || !strings.Contains(err.Error(), "make") {
		t.Errorf("another overlay was accepted: %v", err)
	}
	b, err := os.ReadFile("../../history/backfill.json")
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "old.json")
	if err := os.WriteFile(old, []byte(strings.Replace(string(b), `"specVersion":"0.22-draft"`, `"specVersion":"0.16-draft"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkBackfill(old, "../../overlay/organisations.json"); err == nil {
		t.Error("an older specVersion was accepted")
	}
}

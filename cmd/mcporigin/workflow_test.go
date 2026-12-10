package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The workflow is read as YAML, and what it may upload or cache is a list, not a pattern: a path
// that is not on it (a directory, a glob, an expression, a raw file) fails, so adding one takes a
// change here, which a reviewer sees. Anyone signed in can download an artifact of a public
// repository, and a fork's pull request can restore the cache (SPEC.md, Archive, Where the raw form
// may be).
var (
	// What an artifact may hold: published files and what is derived from them after Redaction.
	artifactPaths = []string{
		"public/v0/history.json", "data/summary.json", "data/overlay-candidates.json",
		"data/platform-candidates.json", "data/namespace-review.json", "data/public.tar.gz", "data/dist.tar.gz",
	}
	// What the cache may save: the sealed readings, the public prominence list, and the
	// timestamped results of public DNS lookups (without TXT contents).
	cacheSavePaths = []string{"data/readings.sealed", "data/prominence.json", registryDNSFile}
	// What it may restore: the same, and the readings of the former cache, which are vetted and
	// saved back sealed, never saved as they are.
	cacheRestorePaths = []string{"data/readings.sealed", "data/prominence.json", "data/readings.json", registryDNSFile}
	// The actions the workflow may use. Another one (an upload or a cache of another kind, a local
	// action) could carry a path this test does not read: add it here, with its paths above, in
	// the same change.
	allowedActions = []string{
		"actions/checkout", "actions/setup-go", "actions/setup-node", "actions/upload-artifact",
		"actions/cache/restore", "actions/cache/save",
	}
)

type wfStep struct {
	Name            string            `yaml:"name"`
	ID              string            `yaml:"id"`
	If              string            `yaml:"if"`
	Uses            string            `yaml:"uses"`
	With            map[string]string `yaml:"with"`
	Env             map[string]string `yaml:"env"`
	Run             string            `yaml:"run"`
	ContinueOnError bool              `yaml:"continue-on-error"`
	TimeoutMinutes  int               `yaml:"timeout-minutes"`
}

func workflowSteps(t *testing.T) []wfStep { return stepsOf(t, "readings.yml") }

func stepsOf(t *testing.T, file string) []wfStep {
	t.Helper()
	b, err := os.ReadFile("../../.github/workflows/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Env   map[string]string `yaml:"env"`
			Steps []wfStep          `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	var steps []wfStep
	for name, j := range wf.Jobs {
		if _, ok := j.Env["ARCHIVE_RAW_KEY"]; ok {
			t.Errorf("job %s has the raw key in its environment: give it to the steps that need it", name)
		}
		steps = append(steps, j.Steps...)
	}
	if len(steps) == 0 {
		t.Fatal("no steps were read from the workflow")
	}
	return steps
}

// paths are the lines of a `path:` input, as the action reads them.
func paths(s wfStep) []string {
	var out []string
	for l := range strings.SplitSeq(s.With["path"], "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func TestWorkflowUsesOnlyActionsThisTestReads(t *testing.T) {
	for _, s := range workflowSteps(t) {
		if s.Uses == "" {
			continue
		}
		name, _, _ := strings.Cut(s.Uses, "@")
		if !slices.Contains(allowedActions, name) {
			t.Errorf("step %q uses %q, which workflow_test.go does not read the paths of", s.Name, s.Uses)
		}
	}
}

func TestWorkflowUploadsOnlyPublishedAndDerivedFiles(t *testing.T) {
	n := 0
	for _, s := range workflowSteps(t) {
		if !strings.HasPrefix(s.Uses, "actions/upload-artifact@") {
			continue
		}
		n++
		if len(paths(s)) == 0 {
			t.Errorf("artifact step %q has no path", s.Name)
		}
		for _, p := range paths(s) {
			if !slices.Contains(artifactPaths, p) {
				t.Errorf("artifact path %q is not on the list of published or derived files", p)
			}
		}
	}
	if n == 0 {
		t.Fatal("no upload-artifact step was found")
	}
}

func TestWorkflowCachesTheReadingsSealedOnly(t *testing.T) {
	saved := map[string]bool{}
	for _, s := range workflowSteps(t) {
		var allowed []string
		switch {
		case strings.HasPrefix(s.Uses, "actions/cache/save@"):
			allowed = cacheSavePaths
		case strings.HasPrefix(s.Uses, "actions/cache/restore@"):
			allowed = cacheRestorePaths
		default:
			continue
		}
		for _, p := range paths(s) {
			if !slices.Contains(allowed, p) {
				t.Errorf("step %q: cache path %q is not allowed", s.Name, p)
			}
			if strings.HasPrefix(s.Uses, "actions/cache/save@") {
				saved[p] = true
			}
		}
	}
	if !saved["data/readings.sealed"] {
		t.Error("no step saves data/readings.sealed")
	}
}

// Every step that is given the raw key runs only after the gate, whose test is exact.
func TestWorkflowGivesTheKeyOnlyBehindTheGate(t *testing.T) {
	keyed := 0
	for _, s := range workflowSteps(t) {
		if _, ok := s.Env["ARCHIVE_RAW_KEY"]; !ok {
			continue
		}
		keyed++
		if !strings.Contains(s.If, "steps.gate.outputs.key == 'true'") {
			t.Errorf("step %q has the raw key but does not wait for the gate", s.Name)
		}
		if strings.Contains(s.If, "github.ref") {
			t.Errorf("step %q compares the ref itself: an expression ignores case", s.Name)
		}
	}
	if keyed == 0 {
		t.Fatal("no step has the raw key: the test reads the workflow wrongly")
	}
	// The save follows this run's own seal.
	for _, s := range workflowSteps(t) {
		if strings.HasPrefix(s.Uses, "actions/cache/save@") && strings.Contains(strings.Join(paths(s), " "), "readings.sealed") &&
			!strings.Contains(s.If, "steps.seal.outputs.sealed == 'true'") {
			t.Errorf("step %q saves the sealed readings without the seal step's word", s.Name)
		}
	}
}

// The former cache holds the readings in the clear: only a run whose key the cache step found valid
// may restore or adopt them, so a gate that is true, which does not know the secret, is not enough.
func TestWorkflowRestoresTheFormerCacheOnlyWithAValidKey(t *testing.T) {
	n := 0
	for _, s := range workflowSteps(t) {
		restores := strings.HasPrefix(s.Uses, "actions/cache/restore@") && slices.Contains(paths(s), "data/readings.json")
		if !restores && !strings.Contains(s.Name, "former cache") {
			continue
		}
		n++
		if !strings.Contains(s.If, "steps.open-cache.outputs.key == 'valid'") {
			t.Errorf("step %q handles the former cache without a valid key", s.Name)
		}
	}
	if n < 2 {
		t.Errorf("found %d steps for the former cache, want its restore and its vetting", n)
	}
}

// The steps that read the versions snapshot or store it have the raw bucket's credentials and the
// key and nothing of the public bucket's or of the deploy's; the walk of the Registry has no secret
// at all, for the 22 minutes it takes.
func TestSnapshotStepsHoldOnlyWhatTheyNeed(t *testing.T) {
	rawOnly := []string{"ARCHIVE_R2_ACCOUNT_ID", "ARCHIVE_RAW_KEY", "ARCHIVE_RAW_ACCESS_KEY_ID", "ARCHIVE_RAW_SECRET_ACCESS_KEY"}
	check := func(file string, s wfStep, secrets bool) {
		t.Helper()
		for name, v := range s.Env {
			if !strings.Contains(v, "secrets.") {
				continue
			}
			if !secrets {
				t.Errorf("%s: step %q has a secret (%s) and should have none", file, s.Name, name)
			} else if !slices.Contains(rawOnly, name) && name != "UPDATE" {
				t.Errorf("%s: step %q has %s, which is not the raw bucket's", file, s.Name, name)
			}
		}
	}
	found := map[string]bool{}
	for _, s := range stepsOf(t, "readings.yml") {
		if s.ID == "backfill" {
			found["backfill"] = true
			check("readings.yml", s, true)
			if !strings.Contains(s.If, "steps.gate.outputs.key == 'true'") || !strings.Contains(s.If, "vars.ARCHIVE_ENABLED == 'true'") {
				t.Errorf("the backfill step does not wait for the gate and the archive: %q", s.If)
			}
		}
	}
	for _, s := range stepsOf(t, "snapshot.yml") {
		switch s.Name {
		case "Walk the Registry":
			found["walk"] = true
			check("snapshot.yml", s, false)
		case "Store the snapshot":
			found["store"] = true
			check("snapshot.yml", s, true)
		}
		if strings.HasPrefix(s.Uses, "actions/upload-artifact") || strings.HasPrefix(s.Uses, "actions/cache") {
			t.Errorf("snapshot.yml: step %q keeps files: the snapshot is raw data", s.Name)
		}
		if _, ok := s.Env["ARCHIVE_RAW_KEY"]; ok && !strings.Contains(s.If, "steps.gate.outputs.key == 'true'") {
			t.Errorf("snapshot.yml: step %q has the key but does not wait for the gate", s.Name)
		}
	}
	for _, name := range []string{"backfill", "walk", "store"} {
		if !found[name] {
			t.Errorf("the %s step was not found", name)
		}
	}
}

// changes compares what publish just wrote with what is live, so it runs after publish and before
// the site is assembled and deployed. Nothing needs its files, so it must not stop the publication,
// and it writes outside public/ so that a step cut off leaves nothing partial there.
func TestWorkflowPublishesTheChanges(t *testing.T) {
	var order []string
	found := false
	for _, s := range workflowSteps(t) {
		for _, cmd := range []string{"publish", "changes", "site"} {
			if strings.Contains(s.Run, "./mcporigin "+cmd+" ") {
				order = append(order, cmd)
			}
		}
		if s.ID != "changes" {
			continue
		}
		found = true
		if !s.ContinueOnError || s.TimeoutMinutes == 0 || s.TimeoutMinutes > 5 {
			t.Errorf("the changes step can stop the run, or take long: %+v", s)
		}
		if !strings.Contains(s.Run, "--out data/changes") || !strings.Contains(s.Run, "mv data/changes/v0/changes.json data/changes/v0/changes.atom public/v0/") {
			t.Errorf("the changes are not made outside public/: %q", s.Run)
		}
	}
	if !found {
		t.Error("no step has the id changes")
	}
	if !slices.Equal(order, []string{"publish", "changes", "site"}) {
		t.Errorf("the workflow runs %q", order)
	}
}

// The step after a failed changes step leaves neither file, whichever the failure left, and nothing
// else is touched. Its script is run as it is.
func TestWorkflowRemovesBothChangesFilesAfterAFailure(t *testing.T) {
	var script string
	for _, s := range workflowSteps(t) {
		if s.If == "steps.changes.outcome != 'success'" {
			script = s.Run
		}
	}
	if script == "" {
		t.Fatal("no step follows a failed changes step")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "public", "v0"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"changes.json", "history.json"} {
		if err := os.WriteFile(filepath.Join(dir, "public", "v0", name), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "-e", "-c", script)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "public", "v0", "*"))
	if len(left) != 1 || filepath.Base(left[0]) != "history.json" {
		t.Errorf("left in public/v0: %q", left)
	}
}

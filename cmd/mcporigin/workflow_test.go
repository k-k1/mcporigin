package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/feed"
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
		// Takes a version, no path of the repository or of data/.
		"sigstore/cosign-installer",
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

// id-token is what signing needs, and only this job has it. No pull request starts the workflow, so
// a fork's pull request never does.
func TestWorkflowPermissions(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		On          map[string]any    `yaml:"on"`
		Permissions map[string]string `yaml:"permissions"`
		Jobs        map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(wf.Permissions, map[string]string{"contents": "read"}) {
		t.Errorf("the workflow's permissions are %v", wf.Permissions)
	}
	if got := wf.Jobs["readings"].Permissions; !maps.Equal(got, map[string]string{"contents": "read", "id-token": "write"}) {
		t.Errorf("the job's permissions are %v", got)
	}
	if got := slices.Sorted(maps.Keys(wf.On)); !slices.Equal(got, []string{"schedule", "workflow_dispatch"}) {
		t.Errorf("the workflow starts on %v", got)
	}
}

// The manifest hashes the bytes that are deployed: it is made after everything that writes dist/,
// and between it and the deploy there are only the steps that sign it or take it out. They run only
// where the run deploys, have no secret and never stop the deploy.
func TestWorkflowSignsTheManifestJustBeforeTheDeploy(t *testing.T) {
	steps := workflowSteps(t)
	at := func(name string) int {
		i := slices.IndexFunc(steps, func(s wfStep) bool { return s.Name == name })
		if i < 0 {
			t.Fatalf("no step %q", name)
		}
		return i
	}
	first, deploy := at("Manifest"), at("Deploy to Cloudflare Pages")
	var names []string
	for _, s := range steps[first:deploy] {
		names = append(names, s.Name)
	}
	if want := []string{"Manifest", "Install cosign", "Sign the manifest", "No manifest"}; !slices.Equal(names, want) {
		t.Fatalf("from the manifest to the deploy the steps are %q, want %q", names, want)
	}
	for _, s := range steps[first:deploy] {
		if !strings.HasPrefix(s.If, "steps.gate.outputs.key == 'true'") || strings.Contains(s.If, "||") {
			t.Errorf("step %q does not wait for the gate: %q", s.Name, s.If)
		}
		if len(s.Env) != 0 || strings.Contains(s.Run, "secrets.") || strings.Contains(fmt.Sprint(s.With), "secrets.") {
			t.Errorf("step %q is given an environment or a secret", s.Name)
		}
		if s.Name != "No manifest" && (!s.ContinueOnError || s.TimeoutMinutes == 0 || s.TimeoutMinutes > 5) {
			t.Errorf("step %q can stop the run, or take long", s.Name)
		}
	}
	for _, s := range steps[:first] {
		if strings.Contains(s.Run, "cosign ") || strings.HasPrefix(s.Uses, "sigstore/") {
			t.Errorf("step %q signs before the manifest", s.Name)
		}
	}
	install := steps[at("Install cosign")]
	if !regexp.MustCompile(`^sigstore/cosign-installer@[0-9a-f]{40}$`).MatchString(install.Uses) || !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(install.With["cosign-release"]) {
		t.Errorf("cosign is not pinned: %s %v", install.Uses, install.With)
	}
	if install.If != "steps.gate.outputs.key == 'true' && steps.manifest.outcome == 'success'" {
		t.Errorf("install runs without a manifest: %q", install.If)
	}
	if got := steps[at("Sign the manifest")].If; got != "steps.gate.outputs.key == 'true' && steps.cosign.outcome == 'success'" {
		t.Errorf("sign: %q", got)
	}
	if got := steps[at("No manifest")].If; got != "steps.gate.outputs.key == 'true' && steps.sign.outcome != 'success'" {
		t.Errorf("no manifest: %q", got)
	}
}

// The sign step's script, run as GitHub runs it with a stand-in for cosign: it signs the manifest
// into the bundle beside it, checks the bundle against this workflow's identity, and fails when
// either command does.
func TestWorkflowSignScript(t *testing.T) {
	var script string
	for _, s := range workflowSteps(t) {
		if s.ID == "sign" {
			script = s.Run
		}
	}
	for _, failing := range []string{"", "sign-blob", "verify-blob"} {
		dir := t.TempDir()
		fake := "#!/bin/sh\necho \"$@\" >> calls\n[ \"$1\" != \"$FAIL\" ]\n"
		if err := os.WriteFile(filepath.Join(dir, "cosign"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAIL="+failing,
			"GITHUB_SERVER_URL=https://github.com", "GITHUB_WORKFLOW_REF=k-k1/mcporigin/.github/workflows/readings.yml@refs/heads/main")
		out, err := cmd.CombinedOutput()
		if (err != nil) != (failing != "") {
			t.Errorf("failing %q: err %v: %s", failing, err, out)
		}
		if failing != "" {
			continue
		}
		calls, err := os.ReadFile(filepath.Join(dir, "calls"))
		if err != nil {
			t.Fatal(err)
		}
		want := "sign-blob --yes --bundle dist/" + feed.ManifestBundleFile + " dist/" + feed.ManifestFile + "\n" +
			"verify-blob --bundle dist/" + feed.ManifestBundleFile + " --certificate-identity " + signerIdentity +
			" --certificate-oidc-issuer " + signerIssuer + " dist/" + feed.ManifestFile + "\n"
		if string(calls) != want {
			t.Errorf("cosign was called with\n%s\nwant\n%s", calls, want)
		}
	}
}

// The step after a failed signature leaves neither the manifest nor the bundle, whichever there is,
// touches nothing else and says so. Its script is run as it is.
func TestWorkflowRemovesTheManifestAndItsBundleAfterAFailure(t *testing.T) {
	var script string
	for _, s := range workflowSteps(t) {
		if s.Name == "No manifest" {
			script = s.Run
		}
	}
	if script == "" {
		t.Fatal("no step follows a failed signature")
	}
	for _, there := range [][]string{{feed.ManifestFile}, {feed.ManifestBundleFile}, {feed.ManifestFile, feed.ManifestBundleFile}, nil} {
		dir := t.TempDir()
		for _, name := range append([]string{feed.InfoFile}, there...) {
			writeFiles(t, filepath.Join(dir, "dist"), map[string]string{name: "{}"})
		}
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = dir
		summary := filepath.Join(dir, "summary")
		cmd.Env = append(os.Environ(), "GITHUB_STEP_SUMMARY="+summary)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		left, _ := filepath.Glob(filepath.Join(dir, "dist", "v0", "*"))
		if len(left) != 1 || filepath.Base(left[0]) != "origin.json" {
			t.Errorf("with %q, left in dist/v0: %q", there, left)
		}
		if !strings.Contains(string(out), "::error::") {
			t.Errorf("no error line: %s", out)
		}
		if b, _ := os.ReadFile(summary); !strings.Contains(string(b), "no manifest") {
			t.Errorf("summary: %q", b)
		}
	}
}

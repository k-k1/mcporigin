package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
		"data/github-accounts.json", "data/account-candidates.json", "data/platform-candidates.json", "data/namespace-review.json", "data/public.tar.gz", "data/dist.tar.gz",
		// What the jobs hand each other: the deploy directory, which is what is published, its
		// manifest and the signature.
		"dist", "!dist/v0/manifest.json", "dist/v0/manifest.json", "signed/manifest.json", "signed/manifest.json.sigstore.json",
	}
	// What the cache may save: the sealed readings, the public prominence list, and the
	// timestamped results of public DNS lookups (without TXT contents), and how often in a row a
	// remote of an approved server was not confirmed, by its URL as published.
	cacheSavePaths = []string{"data/readings.sealed", "data/prominence.json", registryDNSFile, approvalsStateFile}
	// What it may restore: the same, and the readings of the former cache, which are vetted and
	// saved back sealed, never saved as they are.
	cacheRestorePaths = []string{"data/readings.sealed", "data/prominence.json", "data/readings.json", registryDNSFile, approvalsStateFile}
	// The actions the workflow may use. Another one (an upload or a cache of another kind, a local
	// action) could carry a path this test does not read: add it here, with its paths above, in
	// the same change.
	allowedActions = []string{
		"actions/checkout", "actions/setup-go", "actions/setup-node", "actions/upload-artifact",
		"actions/cache/restore", "actions/cache/save", "actions/download-artifact",
	}
)

// approvalsStateFile is what the approvals job keeps between runs.
const approvalsStateFile = "data/approvals-state.json"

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

type wfJob struct {
	Name        string
	Needs       yaml.Node         `yaml:"needs"`
	If          string            `yaml:"if"`
	Permissions map[string]string `yaml:"permissions"`
	Env         map[string]string `yaml:"env"`
	Outputs     map[string]string `yaml:"outputs"`
	Steps       []wfStep          `yaml:"steps"`
}

// jobsOf are a workflow's jobs in the order the file has them.
func jobsOf(t *testing.T, file string) []wfJob {
	t.Helper()
	b, err := os.ReadFile("../../.github/workflows/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs yaml.Node `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	var jobs []wfJob
	for i := 0; i+1 < len(wf.Jobs.Content); i += 2 {
		j := wfJob{}
		if err := wf.Jobs.Content[i+1].Decode(&j); err != nil {
			t.Fatal(err)
		}
		j.Name = wf.Jobs.Content[i].Value
		jobs = append(jobs, j)
	}
	return jobs
}

func stepsOf(t *testing.T, file string) []wfStep {
	t.Helper()
	var steps []wfStep
	for _, j := range jobsOf(t, file) {
		if _, ok := j.Env["ARCHIVE_RAW_KEY"]; ok {
			t.Errorf("job %s has the raw key in its environment: give it to the steps that need it", j.Name)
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
		if s.If == "steps.changes.outcome != 'success' && "+notSkipped {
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

func readingsJobs(t *testing.T) map[string]wfJob {
	t.Helper()
	jobs := map[string]wfJob{}
	var order []string
	for _, j := range jobsOf(t, "readings.yml") {
		jobs[j.Name] = j
		order = append(order, j.Name)
	}
	if !slices.Equal(order, []string{"build", "sign", "deploy", "alert", "approvals", "approvals-issue", "accounts"}) {
		t.Fatalf("the jobs are %q", order)
	}
	return jobs
}

func stepNames(j wfJob) []string {
	var names []string
	for _, s := range j.Steps {
		name := s.Name
		if name == "" {
			name, _, _ = strings.Cut(s.Uses, "@")
		}
		if name == "" {
			name = s.Run
		}
		names = append(names, name)
	}
	return names
}

func stepNamed(t *testing.T, j wfJob, name string) wfStep {
	t.Helper()
	i := slices.IndexFunc(j.Steps, func(s wfStep) bool { return s.Name == name })
	if i < 0 {
		t.Fatalf("job %s has no step %q", j.Name, name)
	}
	return j.Steps[i]
}

// id-token is what signing needs, and only the signing job has it; only the two jobs that
// open issues can write them, and nothing else. No pull request starts the
// workflow, so a fork's pull request never does.
func TestWorkflowPermissions(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		On          map[string]any    `yaml:"on"`
		Permissions map[string]string `yaml:"permissions"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(wf.Permissions, map[string]string{"contents": "read"}) {
		t.Errorf("the workflow's permissions are %v", wf.Permissions)
	}
	jobs := readingsJobs(t)
	if got := jobs["sign"].Permissions; !maps.Equal(got, map[string]string{"contents": "read", "id-token": "write"}) {
		t.Errorf("sign's permissions are %v", got)
	}
	for _, name := range []string{"alert", "approvals-issue"} {
		if got := jobs[name].Permissions; !maps.Equal(got, map[string]string{"issues": "write"}) {
			t.Errorf("%s's permissions are %v", name, got)
		}
	}
	for _, name := range []string{"build", "deploy", "approvals", "accounts"} {
		if got := jobs[name].Permissions; got != nil {
			t.Errorf("%s sets permissions %v: it has the workflow's", name, got)
		}
	}
	if got := slices.Sorted(maps.Keys(wf.On)); !slices.Equal(got, []string{"schedule", "workflow_dispatch"}) {
		t.Errorf("the workflow starts on %v", got)
	}
}

// The signing job holds the identity, so it runs nothing of the repository, has no secret, and uses
// no action but GitHub's two that move artifacts.
func TestWorkflowSignJobRunsNoRepositoryCode(t *testing.T) {
	sign := readingsJobs(t)["sign"]
	want := []string{"Get the manifest", "Install cosign", "Sign the manifest", "Hand the signed pair to the deploy job"}
	if got := stepNames(sign); !slices.Equal(got, want) {
		t.Fatalf("the sign job's steps are %q", got)
	}
	if sign.If != "needs.build.outputs.skip != 'true' && needs.build.outputs.key == 'true' && needs.build.outputs.manifest == 'success'" || sign.Needs.Value != "build" {
		t.Errorf("sign runs when %q after %q", sign.If, sign.Needs.Value)
	}
	if len(sign.Env) != 0 {
		t.Errorf("the sign job has an environment: %v", sign.Env)
	}
	for _, s := range sign.Steps {
		if len(s.Env) != 0 || s.If != "" || s.ContinueOnError || strings.Contains(s.Run+fmt.Sprint(s.With), "secrets.") {
			t.Errorf("step %q has an environment, a condition, a secret or hides its failure", s.Name)
		}
		if name, _, _ := strings.Cut(s.Uses, "@"); s.Uses != "" && name != "actions/download-artifact" && name != "actions/upload-artifact" {
			t.Errorf("step %q uses %s", s.Name, s.Uses)
		}
		for _, cmd := range []string{"mcporigin ", "go ", "npm", "npx", "node ", "python", "./"} {
			if strings.Contains(s.Run, cmd) {
				t.Errorf("step %q runs %q", s.Name, cmd)
			}
		}
	}
}

// The install step's script, with a stand-in for curl: only the file with the pinned digest becomes
// cosign on the path. The download is bounded in time.
func TestWorkflowInstallsOnlyThePinnedCosign(t *testing.T) {
	script := stepNamed(t, readingsJobs(t)["sign"], "Install cosign").Run
	m := regexp.MustCompile(`(?m)^version=(v3\.\d+\.\d+)\ndigest=([0-9a-f]{64})$`).FindStringSubmatch(script)
	if m == nil {
		t.Fatalf("no pinned version and digest: %s", script)
	}
	for _, flag := range []string{"curl --fail", "--max-time", "--retry-max-time", "--proto '=https'"} {
		if !strings.Contains(script, flag) {
			t.Errorf("the download lacks %s", flag)
		}
	}
	// Not the pinned bytes, and then bytes whose digest stands in for the pinned one.
	body := "#!/bin/sh\n"
	sum := sha256.Sum256([]byte(body))
	for _, c := range []struct {
		script string
		ok     bool
	}{{script, false}, {strings.Replace(script, m[2], hex.EncodeToString(sum[:]), 1), true}} {
		dir := t.TempDir()
		fake := "#!/bin/sh\nwhile [ \"$1\" != -o ]; do shift; done\nprintf '#!/bin/sh\\n' > \"$2\"\n"
		if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-e", "-c", c.script)
		cmd.Dir = dir
		onPath := filepath.Join(dir, "path")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "RUNNER_TEMP="+dir, "GITHUB_PATH="+onPath)
		out, err := cmd.CombinedOutput()
		_, installed := os.Stat(filepath.Join(dir, "cosign", "cosign"))
		added, _ := os.ReadFile(onPath)
		if (err == nil) != c.ok || (installed == nil) != c.ok || (len(added) != 0) != c.ok {
			t.Errorf("matching %v: err %v, installed %v, path %q: %s", c.ok, err, installed == nil, added, out)
		}
	}
}

// The manifest hashes the bytes that are deployed: it is the last thing the build does to dist/, the
// deploy directory goes on without it, and the deploy job writes nothing into dist/ but the signed
// pair, which it checks the directory against before deploying.
func TestWorkflowDeploysWhatWasSigned(t *testing.T) {
	jobs := readingsJobs(t)
	build, deploy := jobs["build"], jobs["deploy"]
	names := stepNames(build)
	want := []string{"Manifest", "Hand the manifest to the signing job", "Hand the deploy directory to the deploy job"}
	// After them only the hand-off to the accounts job, which touches nothing (TestWorkflowAccountsJob).
	if got := names[max(0, len(names)-4):]; !slices.Equal(got, append(slices.Clone(want), "Hand the GitHub accounts to the accounts job")) {
		t.Errorf("the build ends with %q", got)
	}
	for _, name := range want {
		s := stepNamed(t, build, name)
		if !strings.HasPrefix(s.If, "steps.gate.outputs.key == 'true'") || strings.Contains(s.If, "||") || len(s.Env) != 0 {
			t.Errorf("step %q does not wait for the gate, or has an environment: %q", name, s.If)
		}
	}
	for _, name := range want[:2] {
		if s := stepNamed(t, build, name); !s.ContinueOnError || s.TimeoutMinutes == 0 || s.TimeoutMinutes > 5 {
			t.Errorf("step %q can stop the publication", name)
		}
	}
	if got := paths(stepNamed(t, build, want[2])); !slices.Equal(got, []string{"dist", "!dist/v0/manifest.json"}) {
		t.Errorf("the deploy directory handed on is %q", got)
	}
	for out, from := range map[string]string{"key": "${{ steps.gate.outputs.key }}", "attempt": "${{ github.run_attempt }}", "manifest": "${{ steps.upload-manifest.outcome }}"} {
		if build.Outputs[out] != from {
			t.Errorf("output %s is %q", out, build.Outputs[out])
		}
	}
	// A failed or skipped signing does not stop the deploy; a failed build does.
	if deploy.If != "!cancelled() && needs.build.result == 'success' && needs.build.outputs.key == 'true' && needs.build.outputs.skip != 'true'" {
		t.Errorf("deploy runs when %q", deploy.If)
	}
	var needs []string
	if err := deploy.Needs.Decode(&needs); err != nil || !slices.Equal(needs, []string{"build", "sign"}) {
		t.Errorf("deploy needs %q (%v)", needs, err)
	}
	got := stepNames(deploy)
	tail := []string{"Get the deploy directory", "Get the signed manifest", "Manifest and bundle, or neither", "Check the deploy directory against the signed manifest", "Deploy to Cloudflare Pages"}
	if !slices.Equal(got[max(0, len(got)-len(tail)):], tail) {
		t.Errorf("the deploy job ends with %q", got)
	}
	if s := stepNamed(t, deploy, "Get the signed manifest"); s.If != "needs.sign.result == 'success'" {
		t.Errorf("the signed pair: %+v", s)
	}
	// Only the deploy job has the Pages secrets.
	for _, j := range jobs {
		for _, s := range j.Steps {
			if strings.Contains(fmt.Sprint(s.Env), "PAGES_DEPLOY_TOKEN") && j.Name != "deploy" {
				t.Errorf("job %s has the deploy token", j.Name)
			}
		}
	}
}

// The sign step's script, run as GitHub runs it with a stand-in for cosign: it signs the manifest
// into the bundle beside it, checks the bundle against this workflow's identity, and fails when
// either command does.
func TestWorkflowSignScript(t *testing.T) {
	script := stepNamed(t, readingsJobs(t)["sign"], "Sign the manifest").Run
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
		bundle, manifest := "signed/"+path.Base(feed.ManifestBundleFile), "signed/"+path.Base(feed.ManifestFile)
		want := "sign-blob --yes --bundle " + bundle + " " + manifest + "\n" +
			"verify-blob --bundle " + bundle + " --certificate-identity " + signerIdentity +
			" --certificate-oidc-issuer " + signerIssuer + " " + manifest + "\n"
		if string(calls) != want {
			t.Errorf("cosign was called with\n%s\nwant\n%s", calls, want)
		}
	}
}

// The deploy job puts the pair into dist/ only when both arrived from a signing that was fetched
// whole. Otherwise dist/ gets neither, whatever the download left, and the run says so.
func TestWorkflowKeepsTheManifestOnlyWithItsBundle(t *testing.T) {
	step := stepNamed(t, readingsJobs(t)["deploy"], "Manifest and bundle, or neither")
	if step.If != "" || step.ContinueOnError || step.Env["SIGNED"] != "${{ steps.signed.outcome }}" {
		t.Fatalf("the step is conditional or reads something else: %+v", step)
	}
	manifest, bundle := path.Base(feed.ManifestFile), path.Base(feed.ManifestBundleFile)
	both := []string{manifest, bundle}
	for _, c := range []struct {
		signed string
		there  []string
		empty  string
		keep   bool
	}{
		{"success", both, "", true},
		{"success", both[:1], "", false},
		{"success", both[1:], "", false},
		{"success", both, bundle, false},
		{"success", both, manifest, false},
		{"success", nil, "", false},
		// A download that failed, a digest mismatch included, may have written both.
		{"failure", both, "", false},
		{"skipped", nil, "", false},
	} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"dist/" + feed.InfoFile: "{}"})
		for _, name := range c.there {
			body := "signed " + name
			if name == c.empty {
				body = ""
			}
			writeFiles(t, dir, map[string]string{"signed/" + name: body})
		}
		cmd := exec.Command("bash", "-e", "-c", step.Run)
		cmd.Dir = dir
		summary := filepath.Join(dir, "summary")
		cmd.Env = append(os.Environ(), "GITHUB_STEP_SUMMARY="+summary, "SIGNED="+c.signed)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		left, _ := filepath.Glob(filepath.Join(dir, "dist", "v0", "*"))
		want := 1
		if c.keep {
			want = 3
			for _, name := range both {
				if b, _ := os.ReadFile(filepath.Join(dir, "dist", "v0", name)); string(b) != "signed "+name {
					t.Errorf("dist has %q as %s", b, name)
				}
			}
		}
		said, _ := os.ReadFile(summary)
		if len(left) != want || strings.Contains(string(out), "::error::") == c.keep || strings.Contains(string(said), "no manifest") == c.keep {
			t.Errorf("signed %s with %q (empty %q): left %q, output %q, summary %q", c.signed, c.there, c.empty, left, out, said)
		}
	}
}

// What one job hands another: each download names an artifact that a job it needs uploads, by that
// job's own attempt, and puts it where the next step reads it. A download whose bytes are not the
// uploaded ones fails: that stops the run, except for the signed pair, which is then left out.
func TestWorkflowArtifactsPairUp(t *testing.T) {
	jobs := readingsJobs(t)
	type hand struct {
		from, upload, to, download, artifact, dest string
		paths                                      []string
		mayFail                                    bool
	}
	hands := []hand{
		{"build", "Hand the manifest to the signing job", "sign", "Get the manifest", "manifest", "signed",
			[]string{"dist/v0/manifest.json"}, false},
		{"build", "Hand the deploy directory to the deploy job", "deploy", "Get the deploy directory", "dist", "dist",
			[]string{"dist", "!dist/v0/manifest.json"}, false},
		{"sign", "Hand the signed pair to the deploy job", "deploy", "Get the signed manifest", "signed", "signed",
			[]string{"signed/manifest.json", "signed/manifest.json.sigstore.json"}, true},
		{"build", "Hand the GitHub accounts to the accounts job", "accounts", "Get the GitHub accounts", "github-accounts", "data",
			[]string{"data/github-accounts.json"}, true},
	}
	for _, h := range hands {
		up, down := stepNamed(t, jobs[h.from], h.upload), stepNamed(t, jobs[h.to], h.download)
		if !strings.HasPrefix(up.Uses, "actions/upload-artifact@") || up.With["name"] != h.artifact+"-${{ github.run_attempt }}" || !slices.Equal(paths(up), h.paths) {
			t.Errorf("%s: %s uploads %q of %q", h.upload, up.Uses, up.With["name"], paths(up))
		}
		if jobs[h.from].Outputs["attempt"] != "${{ github.run_attempt }}" {
			t.Errorf("job %s does not say which attempt it was", h.from)
		}
		var needs []string
		if n := jobs[h.to].Needs; n.Decode(&needs) != nil {
			needs = []string{n.Value}
		}
		if !slices.Contains(needs, h.from) {
			t.Errorf("job %s does not need %s: %q", h.to, h.from, needs)
		}
		// Before v8 a mismatch was only a warning.
		if down.Uses != "actions/download-artifact@v8" || down.With["digest-mismatch"] != "error" {
			t.Errorf("%s: %s, digest-mismatch %q", h.download, down.Uses, down.With["digest-mismatch"])
		}
		if want := h.artifact + "-${{ needs." + h.from + ".outputs.attempt }}"; down.With["name"] != want || down.With["path"] != h.dest {
			t.Errorf("%s gets %q into %q, want %q into %q", h.download, down.With["name"], down.With["path"], want, h.dest)
		}
		if down.ContinueOnError != h.mayFail {
			t.Errorf("%s: continue-on-error %v", h.download, down.ContinueOnError)
		}
	}
	n := 0
	for _, j := range jobs {
		for _, s := range j.Steps {
			if strings.HasPrefix(s.Uses, "actions/download-artifact@") {
				n++
			}
		}
	}
	if n != len(hands) {
		t.Errorf("%d downloads, %d of them checked", n, len(hands))
	}
	// Without it upload-artifact leaves dot files out, and the site deployed would not be the one built.
	if got := stepNamed(t, jobs["build"], "Hand the deploy directory to the deploy job").With["include-hidden-files"]; got != "true" {
		t.Errorf("include-hidden-files is %q", got)
	}
}

// The check before the deploy asks the program whether dist/ is still what the signed manifest says,
// and stops the job when it is not. Without a manifest there is nothing to ask.
func TestWorkflowChecksTheDeployDirectory(t *testing.T) {
	step := stepNamed(t, readingsJobs(t)["deploy"], "Check the deploy directory against the signed manifest")
	if step.If != "" || step.ContinueOnError {
		t.Fatalf("the check can be skipped or ignored: %+v", step)
	}
	for _, signed := range []bool{true, false} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"dist/" + feed.InfoFile: "{}"})
		if signed {
			writeFiles(t, dir, map[string]string{"dist/" + feed.ManifestFile: "{}"})
		}
		fake := "#!/bin/sh\necho \"$@\" > calls\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, "mcporigin"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-e", "-c", step.Run)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
		want := ""
		if signed {
			want = "manifest --dir dist --check\n"
		}
		if (err != nil) != signed || string(calls) != want {
			t.Errorf("signed %v: err %v, calls %q: %s", signed, err, calls, out)
		}
	}
}

// The step names every file over warnBytes, where publish warns, and only those.
func TestWorkflowFindsLargeFiles(t *testing.T) {
	build := readingsJobs(t)["build"]
	step := stepNamed(t, build, "Files near the host's size limit")
	if step.ID != "large" || !step.ContinueOnError || build.Outputs["large"] != "${{ steps.large.outputs.files }}" {
		t.Errorf("the step can stop the publication, or its answer goes nowhere: %+v", step)
	}
	for _, c := range []struct {
		size int64
		want string
	}{
		{warnBytes, "files=\n"},
		{warnBytes + 1, fmt.Sprintf("files=v0/a.json (%d bytes)\n", warnBytes+1)},
	} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"dist/v0/a.json": "", "dist/v0/b.json": "{}"})
		if err := os.Truncate(filepath.Join(dir, "dist/v0/a.json"), c.size); err != nil { // sparse
			t.Fatal(err)
		}
		output := filepath.Join(dir, "output")
		cmd := exec.Command("bash", "-e", "-c", step.Run)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+output)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if got, _ := os.ReadFile(output); string(got) != c.want {
			t.Errorf("%d bytes: output %q, want %q", c.size, got, c.want)
		}
	}
}

// The alert job can write issues, so it runs nothing of the repository and no action, and has no
// secret. It runs after a failure of any job, and never for another branch or a fork.
func TestWorkflowAlertJob(t *testing.T) {
	alert := readingsJobs(t)["alert"]
	var needs []string
	if err := alert.Needs.Decode(&needs); err != nil || !slices.Equal(needs, []string{"build", "sign", "deploy"}) {
		t.Errorf("alert needs %q (%v)", needs, err)
	}
	for _, term := range []string{"github.repository == 'k-k1/mcporigin'", "github.ref == 'refs/heads/main'"} {
		if !requires(alert.If, term) {
			t.Errorf("alert does not require %s: %q", term, alert.If)
		}
	}
	if !strings.HasPrefix(alert.If, "always() && ") || !strings.HasSuffix(alert.If, " && (contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled') || needs.build.outputs.large != '')") {
		t.Errorf("alert runs when %q", alert.If)
	}
	if len(alert.Steps) != 1 || alert.Steps[0].Uses != "" || strings.Contains(fmt.Sprint(alert.Env, alert.Steps), "secrets.") || strings.Contains(alert.Steps[0].Run, "${{") {
		t.Errorf("the alert job uses an action, a secret or an expression in its script: %+v", alert.Steps)
	}
}

// The alert's script with a stand-in for gh, which answers the search for an open issue.
func TestWorkflowAlertScript(t *testing.T) {
	script := stepNamed(t, readingsJobs(t)["alert"], "Open an issue").Run
	const failed, large = "title=readings: a run failed", "title=readings: a file is near the host's size limit"
	for _, c := range []struct {
		name, failed, large, open string
		want, not                 []string
	}{
		{"a failure", "true", "", "", []string{failed, "build: failure", "/actions/runs/12/attempts/3", "assignees[]=k-k1"}, []string{large, "/comments"}},
		{"another failure", "true", "", "7", []string{"repos/k-k1/mcporigin/issues/7/comments", "Again: "}, []string{failed}},
		{"a large file", "false", "v0/a.json (20971521 bytes)", "", []string{large, "v0/a.json (20971521 bytes)"}, []string{failed, "/comments"}},
		{"a large file, known", "false", "v0/a.json (20971521 bytes)", "7", nil, []string{large, failed, "/comments"}},
		{"both", "true", "v0/a.json (20971521 bytes)", "", []string{failed, large}, []string{"/comments"}},
	} {
		dir := t.TempDir()
		fake := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> calls\ncase \"$*\" in *'--method GET'*) printf '%s' \"$OPEN\";; esac\n"
		if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "OPEN="+c.open, "FAILED="+c.failed, "LARGE="+c.large,
			"RESULTS=build: failure, sign: skipped, deploy: skipped", "GITHUB_SERVER_URL=https://github.com",
			"GITHUB_REPOSITORY=k-k1/mcporigin", "GITHUB_REPOSITORY_OWNER=k-k1", "GITHUB_RUN_ID=12", "GITHUB_RUN_ATTEMPT=3")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s", c.name, err, out)
			continue
		}
		b, _ := os.ReadFile(filepath.Join(dir, "calls"))
		calls := string(b)
		for _, w := range append(c.want, "creator=github-actions[bot]") {
			if !strings.Contains(calls, w) {
				t.Errorf("%s: gh was not given %q:\n%s", c.name, w, calls)
			}
		}
		for _, n := range c.not {
			if strings.Contains(calls, n) {
				t.Errorf("%s: gh was given %q:\n%s", c.name, n, calls)
			}
		}
	}
}

// GitHub's answers are for a reviewer: no job waits for them, the hand-off that feeds them comes after
// everything the publication needs and may fail, and the job holds no secret. What it shows and keeps
// is this run's: nothing is uploaded unless the command succeeded.
func TestWorkflowAccountsJob(t *testing.T) {
	jobs := readingsJobs(t)
	job := jobs["accounts"]
	if job.Needs.Value != "build" || !requires(job.If, "needs.build.outputs.skip != 'true'") {
		t.Errorf("accounts runs when %q after %q", job.If, job.Needs.Value)
	}
	for name, j := range jobs {
		needs := []string{j.Needs.Value}
		if j.Needs.Kind == yaml.SequenceNode {
			_ = j.Needs.Decode(&needs)
		}
		if slices.Contains(needs, "accounts") {
			t.Errorf("%s waits for GitHub", name)
		}
	}
	build := jobs["build"].Steps
	if last := build[len(build)-1]; last.Name != "Hand the GitHub accounts to the accounts job" || !last.ContinueOnError || last.TimeoutMinutes == 0 || last.TimeoutMinutes > 5 {
		t.Errorf("the build job ends with %+v", last)
	}
	for _, s := range build {
		if strings.Contains(s.Run, "mcporigin accounts") {
			t.Errorf("the build job asks GitHub in %q", s.Name)
		}
	}
	if strings.Contains(fmt.Sprint(job.Env, job.Steps), "secrets.") {
		t.Error("accounts has a secret")
	}
	for _, s := range job.Steps {
		if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["persist-credentials"] != "false" {
			t.Errorf("checkout %q leaves its token", s.Name)
		}
		if strings.HasPrefix(s.Uses, "actions/upload-artifact@") && s.If != "steps.ask.outcome == 'success'" {
			t.Errorf("the candidates are uploaded when %q", s.If)
		}
	}
	if ask := stepNamed(t, job, "Ask GitHub about accounts"); time.Duration(ask.TimeoutMinutes)*time.Minute < githubBudget+20*time.Second || !ask.ContinueOnError {
		t.Errorf("%+v", ask)
	}
}

// The approvals are compared only with a publication that is live, on the project's own main branch,
// and by a job that holds nothing: no secret, no permission, and it leaves no token in a checkout.
func TestWorkflowApprovalsJobs(t *testing.T) {
	jobs := readingsJobs(t)
	job, issue := jobs["approvals"], jobs["approvals-issue"]
	for _, j := range []wfJob{job, issue} {
		for _, term := range []string{"github.repository == 'k-k1/mcporigin'", "github.ref == 'refs/heads/main'"} {
			if !requires(j.If, term) {
				t.Errorf("%s does not require %s: %q", j.Name, term, j.If)
			}
		}
		if strings.Contains(fmt.Sprint(j.Env, j.Steps), "secrets.") {
			t.Errorf("%s has a secret", j.Name)
		}
	}
	if !requires(job.If, "needs.deploy.result == 'success'") || !requires(issue.If, "needs.approvals.result != 'skipped'") {
		t.Errorf("they run when %q and %q", job.If, issue.If)
	}
	// Were a job of the publication to need them, a failure here could hold it back.
	for _, name := range []string{"build", "sign", "deploy", "alert"} {
		var needs []string
		if n := jobs[name].Needs; n.Kind == yaml.SequenceNode {
			_ = n.Decode(&needs)
		} else {
			needs = []string{n.Value}
		}
		if slices.Contains(needs, "approvals") || slices.Contains(needs, "approvals-issue") {
			t.Errorf("%s waits for the approvals", name)
		}
	}
	for _, s := range job.Steps {
		if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["persist-credentials"] != "false" {
			t.Errorf("checkout %q leaves its token", s.Name)
		}
		if strings.Contains(s.Run, "${{") {
			t.Errorf("step %q has an expression in its script", s.Name)
		}
	}
	compare := stepNamed(t, job, "Compare the approvals").Run
	if strings.Contains(compare, "--write") || strings.Contains(compare, "--add") {
		t.Errorf("the job changes the approvals: %q", compare)
	}
	if save := stepNamed(t, job, "Save the counts"); save.If != "steps.compare.outputs.status == 'ok'" {
		t.Errorf("the counts are saved when %q", save.If)
	}
	if len(issue.Steps) != 1 || issue.Steps[0].Uses != "" || strings.Contains(issue.Steps[0].Run, "${{") {
		t.Errorf("approvals-issue uses an action or an expression in its script: %+v", issue.Steps)
	}
}

// The comparison's script with a stand-in for the program: it never fails the job, and what it hands
// over is the report, or the last line of the error.
func TestWorkflowApprovalsScript(t *testing.T) {
	script := stepNamed(t, readingsJobs(t)["approvals"], "Compare the approvals").Run
	for _, c := range []struct{ name, report, fail, want string }{
		{"nothing", "", "", ""},
		{"a withdrawal", "withdraw a.b/mcp: https://b.a/mcp is warning (issuer)\n", "", "withdraw a.b/mcp: https://b.a/mcp is warning (issuer)"},
		{"a refusal", "", "first\nmcporigin: approvals: `x` … cannot be read", "mcporigin: approvals: 'x' … cannot be read"},
	} {
		dir := t.TempDir()
		fake := "#!/bin/sh\nprintf 'Publication\\n'\nif [ -n \"$FAIL\" ]; then printf '%s\\n' \"$FAIL\" >&2; exit 1; fi\nwhile [ \"$1\" != --report ]; do shift; done\nprintf '%s' \"$REPORT_FILE\" > \"$2\"\n"
		if err := os.WriteFile(filepath.Join(dir, "mcporigin"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		output, summary := filepath.Join(dir, "output"), filepath.Join(dir, "summary")
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "FAIL="+c.fail, "REPORT_FILE="+c.report, "GITHUB_OUTPUT="+output, "GITHUB_STEP_SUMMARY="+summary)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: the job would fail: %v: %s", c.name, err, out)
			continue
		}
		b, _ := os.ReadFile(output)
		m := regexp.MustCompile(`(?s)^status=(ok|failed)\nreport<<(end-[0-9a-f]{32})\n(.*)\n(end-[0-9a-f]{32})\n$`).FindStringSubmatch(string(b))
		if m == nil || m[2] != m[4] || (m[1] == "failed") != (c.fail != "") || strings.TrimSpace(m[3]) != c.want {
			t.Errorf("%s: the output is %q", c.name, b)
		}
		if told, _ := os.ReadFile(summary); !strings.Contains(string(told), "Publication") {
			t.Errorf("%s: the summary is %q", c.name, told)
		}
	}
}

// The issue's script with a stand-in for gh, which knows which issues are open.
func TestWorkflowApprovalsIssueScript(t *testing.T) {
	script := stepNamed(t, readingsJobs(t)["approvals-issue"], "Update the issue").Run
	const (
		todo, broken = "title=approvals: something to withdraw or decide", "title=approvals: the comparison failed"
		one, two     = "withdraw a.b/mcp: https://b.a/mcp is warning (issuer)", "decide c.d/mcp: it is deprecated in the Registry"
		comment7     = "repos/k-k1/mcporigin/issues/7/comments"
		comment8     = "repos/k-k1/mcporigin/issues/8/comments"
		closed       = "state=closed"
	)
	for _, c := range []struct {
		name, status, report string
		// The body of the open issue 7 about the approvals, and whether 8, about a failure, is open.
		body      string
		broken    bool
		want, not []string
	}{
		{"nothing to say", "ok", "", "", false, nil, []string{"title=", "body=", closed}},
		{"the first", "ok", one + "\n", "", false, []string{todo, one, "assignees[]=k-k1", "/actions/runs/12/attempts/3"}, []string{"/comments", closed, broken}},
		{"the same again", "ok", one + "\n", "x\n" + one + "\n", false, []string{"PATCH", one}, []string{todo, "/comments", closed}},
		{"the same, for another reason", "ok", "withdraw a.b/mcp: it is deleted in the Registry", one, false, []string{"PATCH", "it is deleted"}, []string{todo, "/comments", closed}},
		{"one more", "ok", two + "\n" + one + "\n", one, false, []string{"PATCH", comment7, "New in [this run]"}, []string{todo, closed}},
		{"a longer name is another", "ok", "withdraw a.b/mcp-2: x", one, false, []string{comment7}, []string{todo, closed}},
		{"now to withdraw", "ok", "withdraw c.d/mcp: x", two, false, []string{comment7}, []string{todo, closed}},
		{"all done", "ok", "\n", one, false, []string{comment7, closed, "Nothing is left"}, []string{todo}},
		{"a failure", "failed", "too old to decide from", one, false, []string{broken, "too old to decide from"}, []string{todo, "/comments", closed, "PATCH"}},
		{"no comparison", "", "", "", false, []string{broken, "A step before the comparison failed."}, []string{todo}},
		{"another failure", "failed", "x", one, true, nil, []string{"title=", "/comments", closed}},
		{"compared again", "ok", one, one, true, []string{comment8, closed, "PATCH"}, []string{"title=", comment7}},
	} {
		dir := t.TempDir()
		fake := `#!/bin/sh
printf '%s\n' "$@" >> calls
case "$*" in
*'--method GET'*'something to withdraw'*) [ -z "$BODY" ] || printf 7 ;;
*'--method GET'*'comparison failed'*) [ "$BROKEN" != true ] || printf 8 ;;
*'issues/7 --jq .body'*) printf '%s' "$BODY" ;;
esac
`
		if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "STATUS="+c.status, "REPORT="+c.report, "BODY="+c.body,
			"BROKEN="+strconv.FormatBool(c.broken), "GITHUB_SERVER_URL=https://github.com", "GITHUB_REPOSITORY=k-k1/mcporigin",
			"GITHUB_REPOSITORY_OWNER=k-k1", "GITHUB_RUN_ID=12", "GITHUB_RUN_ATTEMPT=3")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s", c.name, err, out)
			continue
		}
		b, _ := os.ReadFile(filepath.Join(dir, "calls"))
		calls := string(b)
		for _, w := range append(c.want, "creator=github-actions[bot]") {
			if !strings.Contains(calls, w) {
				t.Errorf("%s: gh was not given %q:\n%s", c.name, w, calls)
			}
		}
		for _, n := range c.not {
			if strings.Contains(calls, n) {
				t.Errorf("%s: gh was given %q:\n%s", c.name, n, calls)
			}
		}
	}
}

// What every step after the guard of the fallback waits for.
const notSkipped = "steps.recent.outputs.skip != 'true'"

// requires says whether the condition cannot be true without term: it is one of the && operands, and
// no || outside parentheses gets round it.
func requires(cond, term string) bool {
	top := cond
	for group := regexp.MustCompile(`\([^()]*\)`); group.MatchString(top); {
		top = group.ReplaceAllString(top, "x")
	}
	if strings.Contains(top, "||") {
		return false
	}
	for op := range strings.SplitSeq(top, "&&") {
		if strings.TrimSpace(op) == term {
			return true
		}
	}
	return false
}

// The fallback guard is the first thing the build does, only on `schedule`, and nothing after it runs
// when it says skip: no reading, no request to the Registry, no cache saved, no archive write, no
// artifact, no signature and no deploy. A new step has to wait for it too. Of the other side, that a
// run which is not skipped does run them, only the readings step (here) and the DNS observation
// (TestWorkflowTakesTheCronTriggersDispatch) are pinned.
func TestWorkflowSkippedFallbackDoesNothing(t *testing.T) {
	jobs := readingsJobs(t)
	build := jobs["build"]
	guard := build.Steps[0]
	if guard.ID != "recent" || guard.If != "github.event_name == 'schedule'" {
		t.Fatalf("the build does not start with the guard of the scheduled run: id %q, if %q", guard.ID, guard.If)
	}
	// Nothing of it can end the run red, or let it pass for a skip.
	if guard.ContinueOnError || guard.TimeoutMinutes == 0 || guard.TimeoutMinutes > 5 || len(guard.Env) != 0 || guard.Uses != "" {
		t.Errorf("the guard: %+v", guard)
	}
	read := false
	for i, s := range build.Steps[1:] {
		if strings.Contains(s.Run, "./mcporigin read ") {
			read = true
			if s.If != notSkipped {
				t.Errorf("the readings step waits for more than the guard: %q", s.If)
			}
		}
		if !requires(s.If, notSkipped) {
			t.Errorf("step %d (%q) runs in a skipped run: if %q", i+1, stepNames(build)[i+1], s.If)
		}
	}
	if !read {
		t.Error("no step after the guard takes the readings")
	}
	if got := build.Outputs["skip"]; got != "${{ steps.recent.outputs.skip }}" {
		t.Errorf("output skip is %q", got)
	}
	for _, name := range []string{"sign", "deploy"} {
		if !requires(jobs[name].If, "needs.build.outputs.skip != 'true'") {
			t.Errorf("job %s runs after a skipped build: if %q", name, jobs[name].If)
		}
	}
}

// The guard's script as GitHub runs it, with a stand-in for curl. It skips only for a publication
// less than 20 hours old, never fails the run, and does not skip when it cannot tell.
func TestWorkflowGuardScript(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	script := stepNamed(t, readingsJobs(t)["build"], "Skip the fallback when the publication is recent").Run
	info := func(age time.Duration) string {
		return `{"schemaVersion":3,"generatedAt":"` + time.Now().UTC().Add(-age).Format(time.RFC3339) + `"}`
	}
	for _, c := range []struct {
		name, body string
		curlFails  bool
		skip, warn bool
	}{
		{name: "just published", body: info(time.Minute), skip: true},
		{name: "19 hours old", body: info(19*time.Hour + 59*time.Minute), skip: true},
		{name: "20 hours old", body: info(20*time.Hour + time.Minute)},
		{name: "two days old", body: info(48 * time.Hour)},
		{name: "a clock a little behind", body: info(-5 * time.Minute), skip: true},
		{name: "far in the future", body: info(-48 * time.Hour), warn: true},
		{name: "not fetched", curlFails: true, warn: true},
		{name: "cut off", body: info(time.Minute), curlFails: true, warn: true},
		{name: "not JSON", body: "<html>", warn: true},
		{name: "empty", body: "", warn: true},
		{name: "no generatedAt", body: `{"schemaVersion":3}`, warn: true},
		{name: "generatedAt is no time", body: `{"generatedAt":"yesterday"}`, warn: true},
		{name: "generatedAt without a zone", body: `{"generatedAt":"2026-12-10T18:29:04"}`, warn: true},
		{name: "generatedAt is a number", body: `{"generatedAt":1}`, warn: true},
		{name: "not an object", body: `[]`, warn: true},
	} {
		dir := t.TempDir()
		fake := "#!/bin/sh\nprintf '%s\\n' \"$@\" > calls\nwhile [ \"$1\" != -o ]; do shift; done\ncp body \"$2\"\nexit \"$FAIL\"\n"
		if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, dir, map[string]string{"body": c.body})
		fail := "0"
		if c.curlFails {
			fail = "22"
		}
		cmd := exec.Command("bash", "-e", "-c", script)
		cmd.Dir = dir
		output, summary := filepath.Join(dir, "output"), filepath.Join(dir, "summary")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAIL="+fail, "RUNNER_TEMP="+dir,
			"GITHUB_OUTPUT="+output, "GITHUB_STEP_SUMMARY="+summary, "GITHUB_RUN_ID=12", "GITHUB_RUN_ATTEMPT=3")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%s: the run would be red: %v: %s", c.name, err, out)
			continue
		}
		said, _ := os.ReadFile(output)
		told, _ := os.ReadFile(summary)
		want := ""
		if c.skip {
			want = "skip=true\n"
		}
		if string(said) != want || strings.Contains(string(told), "Skipped") != c.skip || strings.Contains(string(out), "::warning::") != c.warn {
			t.Errorf("%s: output %q, summary %q, log %q", c.name, said, told, out)
		}
		calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
		for _, arg := range []string{"--fail", "--max-time", "--retry", "--retry-max-time", "Cache-Control: no-cache", "https://mcporigin.dev/v0/origin.json?run=12-3"} {
			if !slices.Contains(strings.Split(string(calls), "\n"), arg) {
				t.Errorf("%s: curl was not given %q: %q", c.name, arg, calls)
			}
		}
	}
}

// The Cron Trigger's dispatch says so with `trigger`, and is a daily publication as the schedule's
// is: it observes the Registry DNS keys too (SPEC.md, Registry publisher DNS).
func TestWorkflowTakesTheCronTriggersDispatch(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		On struct {
			Dispatch struct {
				Inputs map[string]struct {
					Type     string  `yaml:"type"`
					Default  *string `yaml:"default"`
					Required bool    `yaml:"required"`
				} `yaml:"inputs"`
			} `yaml:"workflow_dispatch"`
		} `yaml:"on"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	in, ok := wf.On.Dispatch.Inputs["trigger"]
	if !ok || in.Type != "string" || in.Default == nil || *in.Default != "" || in.Required {
		t.Errorf("the trigger input is %+v (there: %v)", in, ok)
	}
	dns := stepNamed(t, readingsJobs(t)["build"], "Observe Registry DNS publishing keys")
	if dns.If != "steps.gate.outputs.key == 'true' && (github.event_name == 'schedule' || inputs.trigger == 'cron' || inputs.registry_dns) && "+notSkipped {
		t.Errorf("the Cron Trigger's run does not observe the DNS keys: %q", dns.If)
	}
}

// The scheduler Worker's tests run where the other JS tests do.
func TestWorkflowsRunTheSchedulerTests(t *testing.T) {
	for _, file := range []string{"readings.yml", "tests.yml"} {
		if !slices.ContainsFunc(stepsOf(t, file), func(s wfStep) bool {
			return strings.HasPrefix(s.Run, "node --test ") && strings.Contains(s.Run, " scheduler/*.test.mjs")
		}) {
			t.Errorf("%s does not run scheduler/*.test.mjs", file)
		}
	}
}

// The Cron Trigger comes first. Were GitHub's schedule on time and first, it would find yesterday's
// publication over 20 hours old and run, and the Worker's dispatch would then run as well. Not much
// later either: every hour of it takes one from the delay the 20 hours allow for.
func TestWorkflowScheduleFollowsTheCronTrigger(t *testing.T) {
	daily := func(file, pattern string) int {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(pattern).FindAllStringSubmatch(string(b), -1)
		if len(m) != 1 {
			t.Fatalf("%s: %d daily crons", file, len(m))
		}
		minute, _ := strconv.Atoi(m[0][1])
		hour, _ := strconv.Atoi(m[0][2])
		return 60*hour + minute
	}
	worker := daily("../../scheduler/wrangler.toml", `(?m)^crons = \["(\d+) (\d+) \* \* \*"\]$`)
	fallback := daily("../../.github/workflows/readings.yml", `(?m)^    - cron: "(\d+) (\d+) \* \* \*"$`)
	if d := fallback - worker; d < 15 || d > 60 {
		t.Errorf("the fallback is scheduled %d minutes after the Cron Trigger", d)
	}
}

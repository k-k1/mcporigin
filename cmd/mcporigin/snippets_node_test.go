package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// The client-configuration snippets (site/assets/snippets.js) are pure functions tested with
// node's own runner, so the repository has no JS dependency to install. This runs them as part of
// `go test` when node is on the PATH, and skips otherwise.
func TestSnippetsJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed; run `node --test tests/js/*.test.mjs` where it is")
	}
	files, err := filepath.Glob(filepath.Join("..", "..", "tests", "js", "*.test.mjs"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no JS tests found: %v", err)
	}
	out, err := exec.Command(node, append([]string{"--test"}, files...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("node --test: %v\n%s", err, out)
	}
}

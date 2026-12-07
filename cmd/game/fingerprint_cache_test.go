package main

import (
	"bytes"
	"path/filepath"
	"testing"
)

func Example_gameTool_fingerprint() {
	runPzmExample("fingerprint", "--dry-run")
	// Output:
	// would run game fingerprint
}

// uniqueModule is a committed module whose source is its own, so no
// other test's run of go has cached its package.
func uniqueModule(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "unique")
	gitTree(t, dir, map[string]string{
		".gitignore": "bin/\n",
		"go.mod":     "module example.test/unique\n\ngo " + goLine() + "\n",
		"one.go": "package unique\n\n// Name is this test's own: " + dir +
			"\nfunc Name() string { return \"" + dir + "\" }\n",
		"one_test.go": "package unique\n\nimport \"testing\"\n\n" +
			"func TestName(t *testing.T) {\n\tif Name() == \"\" {\n" +
			"\t\tt.Fatal(\"empty\")\n\t}\n}\n",
	})
	return dir
}

// a release's tests come back from go's cache after a check --cover has
// passed at the same commit: the same go test words, one cached result.
func TestReleaseAfterACheckCoverComesBackCached(t *testing.T) {
	dir := uniqueModule(t)
	here := repoAt(dir)
	call, err := parsedCall("check", []string{"--cover"})
	if err != nil {
		t.Fatal(err)
	}
	var checked, released bytes.Buffer
	err = checkWith(here, blankConfig(), run, &checked, coverWanted(call))
	if err != nil || cached(checked.String()) {
		t.Fatalf("check --cover: %v\n%s", err, &checked)
	}
	err = releaseChecks(here, blankConfig(), releaseCheckAsk{}, run, &released)
	if err != nil || !cached(released.String()) {
		t.Fatalf("release after check --cover: %v\n%s", err, &released)
	}
	t.Logf("release's go test said:\n%s", &released)
}

// the anti-test, and the reason for the change: after a plain check, which
// runs with no profile, go has no result for the release's words, and the
// release's tests run.
func TestAntiReleaseAfterAPlainCheckRunsTheTests(t *testing.T) {
	dir := uniqueModule(t)
	here := repoAt(dir)
	var checked, released bytes.Buffer
	if err := check(here, blankConfig(), run, &checked); err != nil ||
		cached(checked.String()) {
		t.Fatalf("check: %v\n%s", err, &checked)
	}
	err := releaseChecks(here, blankConfig(), releaseCheckAsk{}, run, &released)
	if err != nil || cached(released.String()) {
		t.Fatalf("release after a plain check: %v\n%s", err, &released)
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/fingerprint"
)

// packageFiles are a package's source and its one test.
func packageFiles(name, extra string) map[string]string {
	return map[string]string{
		name + "/" + name + ".go": "package " + name +
			"\n\n// One is one.\nfunc One() int { return 1 }\n" + extra,
		name + "/" + name + "_test.go": "package " + name +
			"\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {\n" +
			"\tif One() != 1 {\n\t\tt.Fatal(\"one\")\n\t}\n}\n",
	}
}

// twoPackages is a committed module of packages p and q.
func twoPackages(t *testing.T) string {
	t.Helper()
	files := map[string]string{".gitignore": "bin/\n",
		"go.mod": "module example.test/two\n\ngo " + goLine() + "\n"}
	for _, name := range []string{"p", "q"} {
		for file, body := range packageFiles(name, "") {
			files[file] = body
		}
	}
	dir := filepath.Join(t.TempDir(), "two")
	gitTree(t, dir, files)
	return dir
}

// fingerprintHash is the sha256 line of a printed fingerprint.
func fingerprintHash(t *testing.T, text string) string {
	t.Helper()
	_, after, found := strings.Cut(text, "sha256 ")
	if !found {
		t.Fatalf("no hash:\n%s", text)
	}
	return after[:strings.Index(after, "\n")]
}

// taking a fingerprint seals each package; the next takes them from
// their seals and runs none, with the same hash; a planted change in one
// package runs that package alone; a tampered entry is said by package
// and run, and the hash is the same throughout, since it is of the tree.
func TestFingerprintRunsOnlyWhatChangedAndSaysWhatItDidNot(t *testing.T) {
	dir := twoPackages(t)
	here := repoAt(dir)
	take := func() (string, string) {
		var out, errs bytes.Buffer
		made, err := fingerprintRun(here, blankConfig(), run, &out, &errs)
		if err != nil {
			t.Fatalf("%v\n%s%s", err, &out, &errs)
		}
		return made.Text(), errs.String()
	}
	first, errs := take()
	if strings.Contains(errs, "sealed and current") {
		t.Fatalf("a first take reused:\n%s", errs)
	}
	second, errs := take()
	if !strings.Contains(errs, "2 sealed and current, not run (p, q)") {
		t.Fatalf("second take ran something:\n%s", errs)
	}
	if fingerprintHash(t, first) != fingerprintHash(t, second) {
		t.Fatalf("reusing changed the hash:\n%s\n%s", first, second)
	}
	commitFiles(t, dir, packageFiles("p", "\n// changed\nfunc Two() int { return 2 }\n"))
	third, errs := take()
	if !strings.Contains(errs, "1 sealed and current, not run (q)") ||
		strings.Contains(errs, "(p") {
		t.Fatalf("a change to p did not run p alone:\n%s", errs)
	}
	if fingerprintHash(t, third) == fingerprintHash(t, second) {
		t.Fatal("a changed package kept the hash")
	}
	entry := filepath.Join(dir, fingerprint.SealFolder, "example.test/two/q",
		"entry.game")
	body, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(body), "counts ", "counts 9", 1)
	if err := os.WriteFile(entry, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	fourth, errs := take()
	if !strings.Contains(errs, "example.test/two/q: entry is changed since "+
		"it was sealed") || !strings.Contains(errs, "1 sealed and current") ||
		fingerprintHash(t, fourth) != fingerprintHash(t, third) {
		t.Fatalf("a tampered entry:\n%s", errs)
	}
}

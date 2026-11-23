package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/signature"
)

// signedTree is a repository with go, its tests and a note committed.
func signedTree(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "signed")
	gitTree(t, dir, map[string]string{
		"a/a.go": "package a\n", "a/a_test.go": "package a\n\n\n",
		"README.md": "# hi\n",
	})
	return dir
}

// signPzm is game signature through the parser, in dir.
func signPzm(t *testing.T, dir string, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := runPzm(append([]string{"signature"}, args...), dir,
		t.TempDir(), t.TempDir(), strings.NewReader(""), &out, &errs)
	return code, out.String(), errs.String()
}

func TestSignaturePrintsAndWritesNothingWithoutWrite(t *testing.T) {
	dir := signedTree(t)
	write(t, filepath.Join(dir, "untracked.go"), "package a\n\n\n\n\n")
	code, out, errs := signPzm(t, dir)
	if code != exitOK || errs != "" {
		t.Fatalf("code %d, errs %q", code, errs)
	}
	if !strings.Contains(out, "go 1, go test 3, everything 5\n"+
		"files     3") {
		t.Fatalf("untracked counted, or lines wrong:\n%s", out)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".game5")); err == nil {
		t.Fatal("wrote without --write")
	}
}

// the anti-test: with --write the one file is there, and it says so.
func TestSignatureWriteFilesTheAnalysis(t *testing.T) {
	dir := signedTree(t)
	code, out, errs := signPzm(t, dir, "--write")
	if code != exitOK || errs != "" {
		t.Fatalf("code %d, errs %q", code, errs)
	}
	if !strings.HasSuffix(out, "wrote "+signature.Analysis+"\n") {
		t.Fatalf("out:\n%s", out)
	}
	first, err := os.ReadFile(filepath.Join(dir, signature.Analysis))
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(first), "\n")
	short := gitAt(t, dir, "rev-parse", "--short=7", "HEAD")
	if head != "written by `game signature` and committed. taken at "+
		short+"." {
		t.Fatalf("first line %q", head)
	}
	// a second run at the same commit writes the same bytes, though the
	// first left its file in the tree
	signPzm(t, dir, "--write")
	second, _ := os.ReadFile(filepath.Join(dir, signature.Analysis))
	if !bytes.Equal(first, second) {
		t.Fatalf("second run differs:\n%s\n%s", first, second)
	}
	// and a change to a tracked file is said at the top
	write(t, filepath.Join(dir, "README.md"), "# changed\n")
	signPzm(t, dir, "--write")
	third, _ := os.ReadFile(filepath.Join(dir, signature.Analysis))
	head, _, _ = strings.Cut(string(third), "\n")
	if !strings.HasSuffix(head, short+"-dirty.") {
		t.Fatalf("first line %q", head)
	}
}

func TestSignatureTakesNoWords(t *testing.T) {
	code, out, errs := signPzm(t, signedTree(t), "here")
	if code == exitOK || out != "" ||
		!strings.Contains(errs, "signature takes no words") {
		t.Fatalf("code %d, out %q, errs %q", code, out, errs)
	}
}

func TestSignatureIsAnErrorOutsideARepository(t *testing.T) {
	dir := t.TempDir()
	code, out, errs := signPzm(t, dir, "--write")
	if code == exitOK || out != "" ||
		!strings.Contains(errs, "signature:") {
		t.Fatalf("code %d, out %q, errs %q", code, out, errs)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".game5")); err == nil {
		t.Fatal("wrote outside a repository")
	}
}

func TestSignatureSaysWhenItCannotWrite(t *testing.T) {
	dir := signedTree(t)
	write(t, filepath.Join(dir, ".game5"), "in the way")
	gitAt(t, dir, "add", ".game5")
	gitAt(t, dir, "commit", "-q", "-m", "in the way")
	code, out, errs := signPzm(t, dir, "--write")
	if code == exitOK || !strings.Contains(errs, "signature") ||
		!strings.Contains(out, "everything") {
		t.Fatalf("code %d, out %q, errs %q", code, out, errs)
	}
}

type shutWriter struct{}

func (shutWriter) Write([]byte) (int, error) { return count.Nothing, os.ErrClosed }

func TestSignatureStopsWhenItCannotPrint(t *testing.T) {
	dir := signedTree(t)
	if err := sign(repoAt(dir), true, shutWriter{}); err == nil {
		t.Fatal("a closed output is an error")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".game5")); err == nil {
		t.Fatal("wrote after a failed print")
	}
}

func Example_gameTool_signature() {
	runPzmExample("signature", "--dry-run")
	// Output:
	// would run game signature
}

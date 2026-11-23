package release_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/release"
)

func TestProjectLicenseStaysInCommittedTree(t *testing.T) {
	work, dist := fixture(t)
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, work.Path("license-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work.Path("local-license"), []byte("inside"),
		0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work.Path(".gitignore"), []byte("ignored-secret\n"),
		0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work.Dir(), "add", "license-link", "local-license", ".gitignore")
	gitIn(t, work.Dir(), "commit", "-q", "-m", "license fixture")
	if err := os.WriteFile(work.Path("ignored-secret"), []byte("ignored"),
		0o600); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(work.Dir(), outside)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		outside, rel, "license-link", "ignored-secret",
	} {
		t.Run(path, func(t *testing.T) {
			options := release.For("x", dist, "v1").Swept(sworn, nil, nil).
				ProjectLicensed(path)
			if _, err := release.Diff(work, options); err == nil {
				t.Errorf("project license %q escaped the committed tree in diff", path)
			}
			if _, err := release.Prepare(work, options); err == nil {
				t.Errorf("project license %q escaped the tree in prepare", path)
			}
			if _, err := work.Git("rev-parse", "--verify",
				"refs/game/release/v1"); err == nil {
				t.Fatal("a refused prepare wrote a release ref")
			}
		})
	}
	diff, err := release.Diff(work,
		release.For("x", dist, "v1").ProjectLicensed("local-license"))
	if err != nil {
		t.Fatal(err)
	}
	body, err := work.Git("show", diff.Tree()+":LICENSE.txt")
	if err != nil || body != "inside" {
		t.Fatalf("local project license: %q, %v", body, err)
	}
	diff, err = release.Diff(work, release.For("x", dist, "v1").Licensed(outside))
	if err != nil {
		t.Fatal(err)
	}
	body, err = work.Git("show", diff.Tree()+":LICENSE.txt")
	if err != nil || body != "outside" {
		t.Fatalf("personal external license: %q, %v", body, err)
	}
}

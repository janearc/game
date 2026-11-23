package release_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/release"
	"github.com/janearc/game/internal/repo"
)

// sshSignature is the line that opens an ssh signature in a tag.
const sshSignature = "-----BEGIN SSH SIGNATURE-----"

// aloneWithGit keeps the git these tests start from the person's own
// settings: a home with nothing in it, and no system config. These tests
// set the environment, so they do not run in parallel.
func aloneWithGit(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// signingKey makes a throwaway ssh key and tells the repository to sign
// with it, as ssh signatures.
func signingKey(t *testing.T, work repo.Repo) {
	t.Helper()
	key := filepath.Join(t.TempDir(), "key")
	out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "",
		"-q", "-f", key).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	gitOn(t, work, "config", "gpg.format", "ssh")
	gitOn(t, work, "config", "user.signingkey", key)
}

// tagOnDist is what dist holds for a tag, as git prints the object.
func tagOnDist(t *testing.T, dist, tag string) string {
	t.Helper()
	return gitIn(t, dist, "cat-file", "-p", "refs/tags/"+tag)
}

// a signed push makes a tag that carries an ssh signature.
func TestPushSignedMakesASignedTag(t *testing.T) {
	aloneWithGit(t)
	work, dist := fixture(t)
	signingKey(t, work)
	options := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, options); err != nil {
		t.Fatal(err)
	}
	if _, err := release.Push(work, options.Signed()); err != nil {
		t.Fatal(err)
	}
	if tag := tagOnDist(t, dist, "v1"); !strings.Contains(tag,
		sshSignature) {
		t.Errorf("the tag on dist is not signed:\n%s", tag)
	}
}

// anti-test: a push that was not asked to sign leaves the tag unsigned,
// even where a key is set.
func TestPushUnsignedMakesAnUnsignedTag(t *testing.T) {
	aloneWithGit(t)
	work, dist := fixture(t)
	signingKey(t, work)
	options := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, options); err != nil {
		t.Fatal(err)
	}
	if _, err := release.Push(work, options); err != nil {
		t.Fatal(err)
	}
	tag := tagOnDist(t, dist, "v1")
	if strings.Contains(tag, sshSignature) {
		t.Errorf("an unsigned push signed the tag:\n%s", tag)
	}
	if !strings.Contains(tag, "tag v1") {
		t.Errorf("dist has no annotated tag v1:\n%s", tag)
	}
}

// a signed push with no signing key set is refused, says what to set,
// and sends nothing.
func TestPushSignedRefusesWithoutAKey(t *testing.T) {
	aloneWithGit(t)
	work, dist := fixture(t)
	options := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, options); err != nil {
		t.Fatal(err)
	}
	_, err := release.Push(work, options.Signed())
	if err == nil {
		t.Fatal("pushed a signed release with no signing key")
	}
	for _, want := range []string{"user.signingkey", "gpg.format ssh"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not say %q", err, want)
		}
	}
	refs := gitIn(t, dist, "for-each-ref")
	if refs != "" {
		t.Errorf("a refused push left refs on dist:\n%s", refs)
	}
	if _, err := work.Git("rev-parse", "--verify", "-q",
		"refs/tags/v1"); err == nil {
		t.Error("a refused push left a tag in the repository")
	}
}

// a signing key set to nothing is no key: git says it without failing,
// and the push is refused as with none.
func TestPushSignedRefusesAnEmptyKey(t *testing.T) {
	aloneWithGit(t)
	work, dist := fixture(t)
	gitIn(t, work.Dir(), "config", "user.signingkey", "")
	options := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, options); err != nil {
		t.Fatal(err)
	}
	_, err := release.Push(work, options.Signed())
	if err == nil || !strings.Contains(err.Error(), "user.signingkey") {
		t.Fatalf("an empty signing key: %v", err)
	}
}

// a push to a branch sends the commit and the tag, and leaves main as
// it was.
func TestPushToABranchLeavesMainAlone(t *testing.T) {
	aloneWithGit(t)
	work, dist := fixture(t)
	options := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	prepared, err := release.Prepare(work, options)
	if err != nil {
		t.Fatal(err)
	}
	res, err := release.Push(work, options.ToBranch("release/v1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped() {
		t.Error("a push to a branch of a new release was skipped")
	}
	branch := gitIn(t, dist, "rev-parse", "refs/heads/release/v1")
	if branch != prepared.Commit() {
		t.Errorf("the branch is at %s, want %s", branch, prepared.Commit())
	}
	tagged := gitIn(t, dist, "rev-parse", "refs/tags/v1^{commit}")
	if tagged != prepared.Commit() {
		t.Errorf("the tag is at %s, want %s", tagged, prepared.Commit())
	}
	if main, _ := work.RemoteMain(dist); main != "" {
		t.Errorf("a push to a branch moved main to %s", main)
	}
}

// when main already holds the commit, a push to a branch sends nothing
// and says it was skipped.
func TestPushToABranchSkipsWhatMainHolds(t *testing.T) {
	aloneWithGit(t)
	work, dist := fixture(t)
	options := release.For("x", dist, "v1").Swept(sworn, nil, nil)
	if _, err := release.Prepare(work, options); err != nil {
		t.Fatal(err)
	}
	if _, err := release.Push(work, options); err != nil {
		t.Fatal(err)
	}
	res, err := release.Push(work, options.ToBranch("release/v1"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Skipped() {
		t.Error("a push of what main holds was not skipped")
	}
	heads := gitIn(t, dist, "for-each-ref", "refs/heads/release")
	if heads != "" {
		t.Errorf("a skipped push made a branch:\n%s", heads)
	}
}

package repo_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/repo"
)

// A remote beginning with an option must never become Git's upload-pack.
// The local repository at refs/heads/main makes the unprotected command
// execute the injected program; no network is involved.
func TestRemoteReadsDoNotTreatDestinationAsOption(t *testing.T) {
	dir := t.TempDir()
	remote := filepath.Join(dir, "refs", "heads", "main")
	if err := os.MkdirAll(filepath.Dir(remote), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init", "--bare", "-q", remote)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	marker := filepath.Join(dir, "executed")
	bad := "--upload-pack=touch " + marker + "; git-upload-pack"
	here := repo.At(dir, repo.Exec())
	for _, read := range []func() error{
		func() error { _, err := here.RemoteMain(bad); return err },
		func() error { _, err := here.RemoteRefs(bad, "v1", ""); return err },
	} {
		if err := read(); err == nil {
			t.Fatal("a remote that is an option was not refused")
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("upload-pack ran: %v", err)
		}
	}
}

package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/repo"
)

// Git variables inherited from a caller must not redirect the private repo.
func TestPrivateGitFiltersRepositoryEnvironment(t *testing.T) {
	outside := t.TempDir()
	initArgs := []string{"init", "-q", "--bare", "."}
	if _, err := privateGit(outside, "", initArgs...); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", outside)
	t.Setenv("GIT_COMMON_DIR", outside)
	t.Setenv("GIT_WORK_TREE", outside)
	t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(outside, "objects"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(outside, "index"))
	t.Setenv("GIT_NAMESPACE", "hostile")
	scratch := t.TempDir()
	if _, err := privateGit(scratch, "", initArgs...); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(scratch, "HEAD")); err != nil {
		t.Fatalf("scratch not initialized: %v", err)
	}
	out, err := privateGit(outside, "", "for-each-ref", "--format=%(refname)")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Fatalf("outside refs changed: %q, %v", out, err)
	}
}

// unused SSH settings do not restrict other tag formats.
func TestUnusedSSHSettingsDoNotBlockPrivateTags(t *testing.T) {
	signed := Options{signed: true}
	settings := "gpg.format\nssh\x00user.signingkey\nrelative/key\x00" +
		"gpg.ssh.program\nrelative/signer\x00" +
		"gpg.ssh.defaultkeycommand\nrelative/key-command\x00"
	args, values, err := tagConfigArgs(settings)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := privateGit(dir, "", "init", "-q", "--bare", "."); err != nil {
		t.Fatal(err)
	}
	if err := validateTagSettings(dir, args, values, Options{}); err != nil {
		t.Fatalf("unused SSH settings blocked unsigned tag: %v", err)
	}
	if err := validateTagSettings(dir, args, values, signed); err == nil {
		t.Fatal("relative active SSH signer was accepted")
	}
	args, values, err = tagConfigArgs("gpg.format\nssh\x00" +
		"user.signingkey\nkey\x00")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateTagSettings(dir, args, values, signed); err == nil {
		t.Fatal("relative SSH key basename was accepted")
	}
	args, values, err = tagConfigArgs(settings + "gpg.format\nopenpgp\x00")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateTagSettings(dir, args, values, signed); err != nil {
		t.Fatalf("unused SSH settings blocked OpenPGP tag: %v", err)
	}
}

// a valueless Git boolean enables signing.
func TestValuelessSigningConfigRemainsEnabled(t *testing.T) {
	args, values, err := tagConfigArgs("tag.gpgsign\x00gpg.format\nssh\x00" +
		"user.signingkey\nrelative/key\x00")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := privateGit(dir, "", "init", "-q", "--bare", "."); err != nil {
		t.Fatal(err)
	}
	if err := validateTagSettings(dir, args, values, Options{}); err == nil {
		t.Fatal("valueless tag.gpgSign did not enable signer checks")
	}
}

// a private signer finds relative and empty PATH entries at source Git's cwd.
func TestPrivateTagSignerPathUsesSourceDirectory(t *testing.T) {
	source := t.TempDir()
	original := "tools" + string(os.PathListSeparator) + "" +
		string(os.PathListSeparator) + source
	t.Setenv("PATH", original)
	got, set, err := tagSignerPath(source)
	if err != nil || !set {
		t.Fatalf("path: %q, %t, %v", got, set, err)
	}
	separator := string(os.PathListSeparator)
	want := source + string(os.PathSeparator) + "tools" +
		separator + source + separator + source
	if got != want {
		t.Fatalf("path %q, want %q", got, want)
	}
}

// a source path with a symlink and .. must retain the kernel's resolution.
func TestPrivateTagSignerPathPreservesSymlinkParents(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.MkdirAll(filepath.Join(target, "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(target, "inner"), link); err != nil {
		t.Skipf("cannot make symlink: %v", err)
	}
	executable := filepath.Join(target, "signer")
	if err := os.WriteFile(executable, []byte("signer"), 0o700); err != nil {
		t.Fatal(err)
	}
	source := link + string(os.PathSeparator) + ".."
	t.Setenv("PATH", ".")
	got, set, err := tagSignerPath(source)
	if err != nil || !set {
		t.Fatalf("path: %q, %t, %v", got, set, err)
	}
	found, err := os.Stat(got + string(os.PathSeparator) + "signer")
	if err != nil {
		t.Fatalf("source signer not found: %v", err)
	}
	want, err := os.Stat(executable)
	if err != nil || !os.SameFile(found, want) {
		t.Fatalf("path %q resolved to the wrong signer: %v", got, err)
	}
}

// linked worktrees use their own root, preserving trailing path whitespace.
func TestPrivateTagSignerDirectoryUsesLinkedWorktree(t *testing.T) {
	root := t.TempDir()
	repository := filepath.Join(root, "repository")
	linked := filepath.Join(root, "linked ")
	if err := os.Mkdir(repository, 0o700); err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git(repository, "init", "-q")
	git(repository, "-c", "user.name=test", "-c", "user.email=x@y",
		"-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty",
		"-m", "seed")
	git(repository, "worktree", "add", "--detach", linked, "HEAD")
	nested := filepath.Join(linked, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := tagSignerDirectory(repo.At(nested, repo.Exec()))
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(linked)
	if err != nil || got != want {
		t.Fatalf("signer directory %q, want %q: %v", got, want, err)
	}
}

// a bare repository signs from the directory in which Git was invoked.
func TestPrivateTagSignerDirectoryUsesBareInvocation(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command("git", "init", "-q", "--bare", root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := tagSignerDirectory(repo.At(nested, repo.Exec()))
	if err != nil || got != nested {
		t.Fatalf("signer directory %q, want %q: %v", got, nested, err)
	}
}

// Windows drive- and root-relative forms must not be mistaken for Unix names.
func TestAmbiguousWindowsSignerPath(t *testing.T) {
	for _, entry := range []string{"C:tools", "z:", `\tools`, "/tools"} {
		if !ambiguousWindowsPath(entry, true) {
			t.Errorf("Windows entry %q was accepted", entry)
		}
		if ambiguousWindowsPath(entry, false) {
			t.Errorf("Unix entry %q was refused", entry)
		}
	}
	for _, entry := range []string{"tools", "my:tools", "", "."} {
		if ambiguousWindowsPath(entry, true) {
			t.Errorf("ordinary relative entry %q was refused", entry)
		}
	}
}

// Windows quoted PATH and ambiguous source forms fail closed on Windows only.
func TestWindowsSignerPathSourceAndQuotes(t *testing.T) {
	for _, source := range []string{"C:repo", `\repo`, "/repo"} {
		err := validateWindowsSignerPath(source, "tools", false, true)
		if err == nil {
			t.Errorf("Windows source %q was accepted", source)
		}
		err = validateWindowsSignerPath(source, "tools", false, false)
		if err != nil {
			t.Errorf("Unix source %q was refused: %v", source, err)
		}
	}
	path := `"C:\Program Files\tools;other";C:\bin`
	if err := validateWindowsSignerPath(`C:\repo`, path, true, true); err == nil {
		t.Fatal("quoted Windows PATH was accepted")
	}
	if err := validateWindowsSignerPath("/repo", path, true, false); err != nil {
		t.Fatalf("quoted Unix PATH was refused: %v", err)
	}
	err := validateWindowsSignerPath(`C:\repo`, `C:\bin`, true, true)
	if err != nil {
		t.Fatalf("absolute Windows source and PATH refused: %v", err)
	}
}

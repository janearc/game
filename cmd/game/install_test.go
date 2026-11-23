package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallGame(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.WriteFile(source, []byte("new game"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "local", "bin")
	var out bytes.Buffer
	if err := installGame(source, dir, &out); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(dir, "game")
	data, err := os.ReadFile(destination)
	if err != nil || string(data) != "new game" {
		t.Fatalf("installed %q, %v", data, err)
	}
	info, err := os.Stat(destination)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("installed mode: %v, %v", info, err)
	}
	if !strings.Contains(out.String(), destination) {
		t.Fatalf("install did not say where: %q", out.String())
	}
	if err := os.WriteFile(source, []byte("newer game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := installGame(source, dir, &out); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(destination)
	if err != nil || string(data) != "newer game" {
		t.Fatalf("replacement %q, %v", data, err)
	}
	if err := installGame(filepath.Join(root, "missing"), dir, &out); err == nil {
		t.Fatal("missing source succeeded")
	}
	data, err = os.ReadFile(destination)
	if err != nil || string(data) != "newer game" {
		t.Fatalf("failed install changed game: %q, %v", data, err)
	}
}

func TestInstallDirectoryPreference(t *testing.T) {
	for _, each := range []struct{ flag, environment, want string }{
		{"/flag", "/environment", "/flag"},
		{"", "/environment", "/environment"},
		{"", "", ""},
	} {
		if got := installDir(each.flag, each.environment); got != each.want {
			t.Errorf("installDir(%q, %q) = %q, want %q", each.flag,
				each.environment, got, each.want)
		}
	}
}

// Installing a sidecar preserves its exact bytes; only the verifier can
// decide whether that signature is trusted.
func TestInstallCopiesSignatureAndRemovesStaleOne(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dir := filepath.Join(root, "bin")
	if err := os.WriteFile(source, []byte("one"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source+".sig", []byte("signature one"),
		0o600); err != nil {
		t.Fatal(err)
	}
	if err := installGame(source, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	sig := filepath.Join(dir, "game.sig")
	if data, err := os.ReadFile(sig); err != nil ||
		string(data) != "signature one" {
		t.Fatalf("installed signature %q: %v", data, err)
	}
	// The installer transfers bytes; it does not claim this arbitrary
	// replacement is valid or trusted.
	if err := os.WriteFile(source+".sig", []byte("not a signature"),
		0o600); err != nil {
		t.Fatal(err)
	}
	if err := installGame(source, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(sig); err != nil ||
		string(data) != "not a signature" {
		t.Fatalf("replacement signature %q: %v", data, err)
	}
	if err := os.Remove(source + ".sig"); err != nil {
		t.Fatal(err)
	}
	if err := installGame(source, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(sig); !os.IsNotExist(err) {
		t.Fatalf("stale signature remains: %v", err)
	}
}

// Installing the running binary to its own directory preserves its pair.
func TestInstallOntoItselfPreservesSignature(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "game")
	for name, value := range map[string]string{
		source: "same binary", source + ".sig": "same signature",
	} {
		if err := os.WriteFile(name, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := installGame(source, dir, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		source: "same binary", source + ".sig": "same signature",
	} {
		if got, err := os.ReadFile(name); err != nil || string(got) != want {
			t.Fatalf("%s changed to %q: %v", name, got, err)
		}
	}
}

// A signature that cannot be staged must leave the old pair alone.
func TestInstallLeavesPairWhenSignatureCannotBeRead(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dir := filepath.Join(root, "bin")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		source: "new", filepath.Join(dir, "game"): "old",
		filepath.Join(dir, "game.sig"): "old signature",
	} {
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(source+".sig", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := installGame(source, dir, &bytes.Buffer{}); err == nil {
		t.Fatal("a signature directory was accepted")
	}
	for name, want := range map[string]string{
		filepath.Join(dir, "game"):     "old",
		filepath.Join(dir, "game.sig"): "old signature",
	} {
		if data, err := os.ReadFile(name); err != nil || string(data) != want {
			t.Fatalf("%s changed to %q: %v", name, data, err)
		}
	}
}

// A failure replacing the binary restores the old signature.
func TestInstallRestoresSignatureWhenBinaryCannotBeReplaced(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dir := filepath.Join(root, "bin")
	if err := os.MkdirAll(filepath.Join(dir, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		source: "new", source + ".sig": "new signature",
		filepath.Join(dir, "game.sig"): "old signature",
	} {
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := installGame(source, dir, &bytes.Buffer{}); err == nil {
		t.Fatal("a directory was replaced as a binary")
	}
	data, err := os.ReadFile(filepath.Join(dir, "game.sig"))
	if err != nil || string(data) != "old signature" {
		t.Fatalf("old signature not restored: %q, %v", data, err)
	}
}

// A dangling source sidecar is an error, not an unsigned source.
func TestInstallRefusesDanglingSourceSignature(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dir := filepath.Join(root, "bin")
	if err := os.WriteFile(source, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing"),
		source+".sig"); err != nil {
		t.Fatal(err)
	}
	if err := installGame(source, dir, &bytes.Buffer{}); err == nil {
		t.Fatal("dangling signature was treated as absent")
	}
	if _, err := os.Stat(filepath.Join(dir, "game")); !os.IsNotExist(err) {
		t.Fatalf("binary installed after a missing signature: %v", err)
	}
}

// An existing signature symlink belongs to the operator; do not replace it.
func TestInstallRefusesDestinationSignatureSymlink(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dir := filepath.Join(root, "bin")
	target := filepath.Join(root, "kept")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		source: "new", filepath.Join(dir, "game"): "old", target: "kept",
	} {
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sig := filepath.Join(dir, "game.sig")
	if err := os.Symlink(target, sig); err != nil {
		t.Fatal(err)
	}
	if err := installGame(source, dir, &bytes.Buffer{}); err == nil {
		t.Fatal("an existing signature symlink was replaced")
	}
	for name, want := range map[string]string{
		filepath.Join(dir, "game"): "old", target: "kept",
	} {
		if got, err := os.ReadFile(name); err != nil || string(got) != want {
			t.Fatalf("%s changed to %q: %v", name, got, err)
		}
	}
	if info, err := os.Lstat(sig); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("signature symlink changed: %v", err)
	}
}

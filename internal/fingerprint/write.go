package fingerprint

import (
	"fmt"
	"os"
	"strings"

	"github.com/janearc/game/internal/repo"
)

// folderMode and fileMode are what the folder and the file are made with:
// the owner writes, everyone reads, defined by sys/stat.h's bits.
const (
	folderMode = 0o755
	fileMode   = 0o644
)

// FileName is the name a release's fingerprint is filed under, in Folder.
// a slash in the tag becomes a dash, so the name is one file's.
func FileName(tag string) string {
	safe := strings.NewReplacer("/", "-", "\\", "-").Replace(tag)
	return FilePrefix + safe + FileSuffix
}

// Write files the fingerprint under Folder, named for the release's tag,
// through an os.Root on the repository, and says where, relative to it.
func Write(here repo.Repo, made Fingerprint, tag string) (string, error) {
	root, err := os.OpenRoot(here.Dir())
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.MkdirAll(Folder, folderMode); err != nil {
		return "", fmt.Errorf("fingerprint: %w", err)
	}
	filed := Folder + "/" + FileName(tag)
	err = root.WriteFile(filed, []byte(made.Text()), fileMode)
	if err != nil {
		return "", fmt.Errorf("fingerprint: %w", err)
	}
	return filed, nil
}

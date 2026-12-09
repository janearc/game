package fingerprint

import "strings"

// folderMode and fileMode are what a folder and a file are made with:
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

// Path is where a release carries its fingerprint, from the top of the
// release's tree: its name under Folder. it is never written in the
// working tree; the release commit holds it.
func Path(tag string) string {
	return Folder + "/" + FileName(tag)
}

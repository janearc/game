package main

// game aslr: whether the binaries game builds can be loaded anywhere.
// ASLR is a property of a Mach-O executable's header, so the check reads
// the file and refuses an executable without PIE.
//
// A dylib and a framework bundle are position-independent by their
// filetype and pass; only an executable slice is asked for the flag.

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// folderMode is the mode the folders game keeps under bin/ are made
// with, bin/.cover, bin/stack and bin/include: the owner writes, the
// group reads and enters, others have no way in.
const folderMode = 0o750 // rwxr-x---, defined by sys/stat.h's bits

// binMode is the mode bin/ itself is made with: the owner writes,
// everyone reads and enters. A build's programs are run by other
// accounts, a container's user on a bind mount or a CI runner.
const binMode = 0o755 // rwxr-xr-x, defined by sys/stat.h's bits

// makeBin makes bin/ under dir, if it is not there, with binMode. A
// folder made under it by MkdirAll would otherwise make it first, with
// its own mode.
func makeBin(dir string) error {
	return os.MkdirAll(filepath.Join(dir, "bin"), binMode)
}

// otool is the program game reads a Mach-O header from.
const otool = "otool"

// errASLRLanguage is aslr with no word, or a word that is not go.
var errASLRLanguage = errors.New("aslr: name go")

// errNoBinaries is aslr with no Mach-O binary to check.
var errNoBinaries = errors.New(
	"aslr: no Mach-O binary in bin/; game build first")

// errNoHeader is otool output game cannot read a Mach header from.
var errNoHeader = errors.New("aslr: an otool line it cannot read")

// machoMagics are the first four bytes of a Mach-O file: the thin 32-bit
// and 64-bit forms in either byte order, and the fat container, each
// as mach-o/loader.h and mach-o/fat.h have defined them.
//
//ninja:vow table the magics are defined by mach-o's headers, not measured
var machoMagics = [][]byte{
	{0xfe, 0xed, 0xfa, 0xce}, // MH_MAGIC, defined in mach-o/loader.h
	{0xce, 0xfa, 0xed, 0xfe}, // MH_CIGAM, defined in mach-o/loader.h
	{0xfe, 0xed, 0xfa, 0xcf}, // MH_MAGIC_64, defined in mach-o/loader.h
	{0xcf, 0xfa, 0xed, 0xfe}, // MH_CIGAM_64, defined in mach-o/loader.h
	{0xca, 0xfe, 0xba, 0xbe}, // FAT_MAGIC, defined in mach-o/fat.h
	{0xbe, 0xba, 0xfe, 0xca}, // FAT_CIGAM
	{0xca, 0xfe, 0xba, 0xbf}, // FAT_MAGIC_64
	{0xbf, 0xba, 0xfe, 0xca}, // FAT_CIGAM_64
}

// magicBytes is how many bytes a Mach-O magic is, defined as four.
const magicBytes = 4

// aslrVerb is game aslr go: every cmd/* built and its binaries checked.
func aslrVerb(here repo.Repo, _ config.Config, call pzm.Call) error {
	return aslr(here.Dir(), call.Args(), run, call.Out())
}

// aslr is aslrVerb in dir, building with by.
func aslr(dir string, args []string, by runner, out io.Writer) error {
	word, rest, _ := verbWord(args)
	if word == "go" {
		return aslrGo(dir, rest, by, out)
	}
	if word == "" {
		return errASLRLanguage
	}
	return fmt.Errorf("%w, not %q", errASLRLanguage, word)
}

// aslrGo is game aslr go: every cmd/* built into bin/, then checked.
func aslrGo(dir string, args []string, by runner, out io.Writer) error {
	if word, _, said := verbWord(args); said {
		return fmt.Errorf("aslr go: %q is a word", word)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "cmd"))
	if err != nil {
		return fmt.Errorf("aslr go: no cmd/ directory to build")
	}
	err = makeBin(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		program := filepath.Join("bin", name)
		_, err := by(dir, "go", "build", "-trimpath", "-o", program,
			"./cmd/"+name)
		if err != nil {
			return err
		}
	}
	return aslrBin(dir, by, out, filepath.Rel)
}

type relativePath func(string, string) (string, error)

// aslrBin is aslr over every Mach-O already in bin/: each executable
// must be PIE. Nothing in bin/ or no Mach-O in it stops it. relative
// finds each one's path under dir.
func aslrBin(
	dir string, by runner, out io.Writer, relative relativePath,
) error {
	bins, err := machOBinaries(dir)
	if err != nil {
		return err
	}
	for _, program := range bins {
		rel, err := relative(dir, program)
		if err != nil {
			return err
		}
		if err := checkPIE(by, dir, rel, out); err != nil {
			return err
		}
	}
	return nil
}

// checkPIE reads program's Mach header and refuses it without PIE, or
// says it is.
func checkPIE(by runner, dir, program string, out io.Writer) error {
	ok, err := binaryPIE(by, dir, program)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("aslr: %s is not position-independent",
			program)
	}
	fmt.Fprintf(out, "aslr: %s is PIE\n", program)
	return nil
}

// binaryPIE checks thin files and standard universal files natively. otool
// handles the remaining universal magics and must report every architecture.
func binaryPIE(by runner, dir, program string) (bool, error) {
	file, err := os.Open(filepath.Join(dir, program))
	if err != nil {
		return false, err
	}
	defer file.Close()
	var header [4]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return false, err
	}
	switch binary.BigEndian.Uint32(header[:]) {
	case macho.MagicFat:
		fat, err := macho.NewFatFile(file)
		if err != nil {
			return false, err
		}
		for _, arch := range fat.Arches {
			if arch.Type == macho.TypeExec && arch.Flags&macho.FlagPIE == 0 {
				return false, nil
			}
		}
		return true, nil
	case 0xbebafeca, 0xcafebabf, 0xbfbafeca:
		said, err := by(dir, otool, "-arch", "all", "-hv", program)
		if err != nil {
			return false, err
		}
		return pieIn(said)
	default:
		thin, err := macho.NewFile(file)
		if err != nil {
			return false, err
		}
		return thin.Type != macho.TypeExec || thin.Flags&macho.FlagPIE != 0, nil
	}
}

// machOBinaries is every regular Mach-O under bin/, with any hidden
// folder such as bin/.cover left out.
func machOBinaries(dir string) ([]string, error) {
	finding := &findingMachO{bin: filepath.Join(dir, "bin"),
		relative: filepath.Rel}
	err := filepath.WalkDir(finding.bin, finding.visit)
	if errors.Is(err, fs.ErrNotExist) ||
		(err == nil && count.None(len(finding.out))) {
		return nil, errNoBinaries
	}
	return finding.out, err
}

// findingMachO is a walk of bin/ for Mach-O files, and those found.
type findingMachO struct {
	bin      string
	out      []string
	relative relativePath
}

// visit reads one entry: a hidden folder is skipped whole, a hidden
// file is passed, and a Mach-O file is kept.
func (find *findingMachO) visit(path string, entry fs.DirEntry,
	err error) error {
	if err != nil {
		return err
	}
	if path == find.bin {
		return nil
	}
	rel, err := find.relative(find.bin, path)
	if err != nil {
		return err
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(part, ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
	}
	if entry.IsDir() {
		return nil
	}
	if isMachO(path) {
		find.out = append(find.out, path)
	}
	return nil
}

// isMachO says whether a file begins with a Mach-O magic.
func isMachO(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var head [magicBytes]byte
	if _, err := io.ReadFull(file, head[:]); err != nil {
		return false
	}
	for _, magic := range machoMagics {
		if bytes.Equal(head[:], magic) {
			return true
		}
	}
	return false
}

// pieIn reads otool -hv's headers and says whether every executable in
// them has PIE. A dylib or a bundle is position-independent and not asked.
func pieIn(hv string) (bool, error) {
	heads, err := machoHeads(hv)
	if err != nil {
		return false, err
	}
	for _, head := range heads {
		if head.filetype == "EXECUTE" && !hasFlag(head.flags, "PIE") {
			return false, nil
		}
	}
	return true, nil
}

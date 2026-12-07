package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/janearc/game/internal/count"
)

// pieHeader is otool -hv for an executable with PIE on.
const pieHeader = "Mach header\n" +
	"      magic  cputype cpusubtype  caps    filetype ncmds sizeofcmds      flags\n" +
	"MH_MAGIC_64    ARM64        ALL  0x00     EXECUTE    16        744   " +
	"NOUNDEFS DYLDLINK TWOLEVEL PIE\n"

// noPieHeader is the same executable without PIE.
const noPieHeader = "Mach header\n" +
	"MH_MAGIC_64    ARM64        ALL  0x00     EXECUTE    16        744   " +
	"NOUNDEFS DYLDLINK TWOLEVEL\n"

// dylibHeader is a dylib, which is position-independent without the flag.
const dylibHeader = "MH_MAGIC_64    ARM64        ALL  0x00       DYLIB    16       744   " +
	"DYLDLINK TWOLEVEL NO_REEXPORTED_DYLIBS\n"

// An executable needs PIE; a dylib passes; no header is refused.
func TestPieInReadsTheHeaders(t *testing.T) {
	t.Parallel()
	for name, each := range map[string]struct {
		hv   string
		pie  bool
		want error
	}{
		"executable": {pieHeader, true, nil},
		"not pie":    {noPieHeader, false, nil},
		"dylib":      {dylibHeader, true, nil},
		"junk":       {"hello\n", false, errNoHeader},
	} {
		got, err := pieIn(each.hv)
		if got != each.pie || !errors.Is(err, each.want) {
			t.Errorf("%s: %v %v, want %v %v", name, got, err, each.pie,
				each.want)
		}
	}
}

// A fat file with one slice not pie is refused.
func TestPieInHoldsEverySlice(t *testing.T) {
	t.Parallel()
	ok, err := pieIn(pieHeader + noPieHeader)
	if err != nil || ok {
		t.Errorf("a non-pie slice passed: %v %v", ok, err)
	}
}

// A Mach-O magic is read from the file's first four bytes.
func TestIsMachOReadsTheMagic(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mach := writeMach(t, dir, "bin")
	shutFile := os.FileMode(0o600)
	text := filepath.Join(dir, "txt")
	if err := os.WriteFile(text, []byte("not a mach-o"), shutFile); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, shutFile); err != nil {
		t.Fatal(err)
	}
	if !isMachO(mach) || isMachO(text) || isMachO(empty) {
		t.Errorf("mach %v, text %v, empty %v", isMachO(mach), isMachO(text),
			isMachO(empty))
	}
}

// writeMach writes a file whose first bytes are a Mach-O magic.
func writeMach(t *testing.T, dir, rel string) string {
	t.Helper()
	path := filepath.Join(dir, rel)
	openDir := os.FileMode(0o755)
	if err := os.MkdirAll(filepath.Dir(path), openDir); err != nil {
		t.Fatal(err)
	}
	body := thinMachFixture(binary.LittleEndian, macho.Magic64, macho.CpuArm64, macho.TypeExec, macho.FlagPIE)
	shutFile := os.FileMode(0o600)
	if err := os.WriteFile(path, body, shutFile); err != nil {
		t.Fatal(err)
	}
	return path
}

// machOBinaries finds the Mach-O files and leaves the hidden folders alone.
func TestMachOBinariesFindsOnlyTheBinaries(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeMach(t, dir, "bin/app")
	writeMach(t, dir, "bin/App.app/Contents/MacOS/App")
	writeMach(t, dir, "bin/.cover/a.o")
	shutFile := os.FileMode(0o600)
	if err := os.WriteFile(filepath.Join(dir, "bin", "text.txt"), nil,
		shutFile); err != nil {
		t.Fatal(err)
	}
	got, err := machOBinaries(dir)
	if err != nil {
		t.Fatal(err)
	}
	var rel []string
	for _, found := range got {
		under, _ := filepath.Rel(dir, found)
		rel = append(rel, filepath.ToSlash(under))
	}
	slices.Sort(rel)
	want := []string{"bin/App.app/Contents/MacOS/App", "bin/app"}
	if !slices.Equal(rel, want) {
		t.Errorf("got %v", rel)
	}
}

// no bin/, and a bin/ with no Mach-O, are both refused.
func TestMachOBinariesRefusesNothingToCheck(t *testing.T) {
	t.Parallel()
	if _, err := machOBinaries(t.TempDir()); !errors.Is(err, errNoBinaries) {
		t.Errorf("no bin: %v", err)
	}
	dir := t.TempDir()
	openDir := os.FileMode(0o755)
	if err := os.Mkdir(filepath.Join(dir, "bin"), openDir); err != nil {
		t.Fatal(err)
	}
	if _, err := machOBinaries(dir); !errors.Is(err, errNoBinaries) {
		t.Errorf("empty bin: %v", err)
	}
}

// a binary without PIE fails the check.
func TestAslrRefusesANonPieBinary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	openDir := os.FileMode(0o755)
	if err := os.MkdirAll(filepath.Join(dir, "cmd", "hello"), openDir); err != nil {
		t.Fatal(err)
	}
	path := writeMach(t, dir, "bin/hello")
	if err := os.WriteFile(path, thinMachFixture(binary.BigEndian, macho.Magic32, macho.Cpu386, macho.TypeExec, 0), 0600); err != nil {
		t.Fatal(err)
	}
	stand := &tools{}
	var out bytes.Buffer
	err := aslrGo(dir, nil, stand.run, &out)
	if err == nil || !strings.Contains(err.Error(), "is not position-independent") {
		t.Errorf("err %v", err)
	}
}

// aslr with no word, or a word it does not know, is refused before any
// tool runs.
func TestAslrRefusesWhatItCannotCheck(t *testing.T) {
	t.Parallel()
	for name, each := range map[string]struct {
		args []string
		want error
	}{
		"which":   {nil, errASLRLanguage},
		"rust":    {[]string{"rust"}, errASLRLanguage},
		"c":       {[]string{"c", "t.c"}, errASLRLanguage},
		"go word": {[]string{"go", "extra"}, nil},
	} {
		stand := &tools{}
		var out bytes.Buffer
		err := argsAslrBy(t, t.TempDir(), each.args, stand.run, &out)
		switch name {
		case "go word":
			if err == nil || count.Positive(len(stand.calls)) {
				t.Errorf("go word: %v, calls %+v", err, stand.calls)
			}
		default:
			if !errors.Is(err, each.want) ||
				count.Positive(len(stand.calls)) {
				t.Errorf("%s: %v, calls %+v", name, err, stand.calls)
			}
		}
	}
}

// aslr go builds every cmd/* then checks what is in bin/.
func TestAslrGoBuildsThenChecks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	openDir := os.FileMode(0o755)
	if err := os.MkdirAll(filepath.Join(dir, "cmd", "hello"), openDir); err != nil {
		t.Fatal(err)
	}
	writeMach(t, dir, "bin/hello")
	stand := &tools{}
	var out bytes.Buffer
	err := aslrGo(dir, nil, stand.run, &out)
	want := []call{
		{dir, "go", []string{"build", "-trimpath", "-o", "bin/hello",
			"./cmd/hello"}},
	}
	if err != nil || !slices.EqualFunc(stand.calls, want, sameCall) {
		t.Errorf("err %v, calls %+v", err, stand.calls)
	}
}

func thinMachFixture(order binary.AppendByteOrder, magic uint32, cpu macho.Cpu, kind macho.Type, flags uint32) []byte {
	var header []byte
	for _, word := range []uint32{magic, uint32(cpu), 0, uint32(kind), 0, 0, flags} {
		header = order.AppendUint32(header, word)
	}
	if magic == macho.Magic64 {
		header = order.AppendUint32(header, 0)
	}
	return header
}

func TestUniversalPIERequiresEveryArchitecture(t *testing.T) {
	for _, flags := range []uint32{0, macho.FlagPIE} {
		first := thinMachFixture(binary.LittleEndian, macho.Magic64, macho.CpuArm64, macho.TypeExec, macho.FlagPIE)
		second := thinMachFixture(binary.BigEndian, macho.Magic32, macho.Cpu386, macho.TypeExec, flags)
		var image []byte
		for _, word := range []uint32{macho.MagicFat, 2, uint32(macho.CpuArm64), 0, 48, uint32(len(first)), 0, uint32(macho.Cpu386), 0, uint32(48 + len(first)), uint32(len(second)), 0} {
			image = binary.BigEndian.AppendUint32(image, word)
		}
		dir := t.TempDir()
		magicFile(t, dir, "app", append(append(image, first...), second...))
		ok, err := binaryPIE(notRun(t), dir, "app")
		if err != nil || ok != (flags != 0) {
			t.Fatalf("flags %x: PIE=%t error=%v", flags, ok, err)
		}
	}
}

func swappedFatFixture(t *testing.T, dir string) {
	t.Helper()
	path := writeMach(t, dir, "bin/sample")
	if err := os.WriteFile(path, []byte{0xbe, 0xba, 0xfe, 0xca}, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestNativePIEInspectsThinHeaders(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order binary.AppendByteOrder
		magic uint32
		kind  macho.Type
		flags uint32
		want  bool
	}{
		{"thin32-le", binary.LittleEndian, macho.Magic32, macho.TypeExec, 0, false},
		{"thin32-be", binary.BigEndian, macho.Magic32, macho.TypeDylib, 0, true},
		{"thin64-le", binary.LittleEndian, macho.Magic64, macho.TypeExec, macho.FlagPIE, true},
		{"thin64-be", binary.BigEndian, macho.Magic64, macho.TypeExec, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			magicFile(t, dir, "app", thinMachFixture(tc.order, tc.magic, macho.Cpu386, tc.kind, tc.flags))
			got, err := binaryPIE(notRun(t), dir, "app")
			if err != nil || got != tc.want {
				t.Fatalf("PIE=%t err=%v", got, err)
			}
		})
	}
	dir := t.TempDir()
	magicFile(t, dir, "bad", []byte{0xcf, 0xfa, 0xed, 0xfe, 0})
	if _, err := binaryPIE(notRun(t), dir, "bad"); err == nil {
		t.Fatal("truncated Mach-O accepted")
	}
}

package lint_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/lint"
)

func TestStaticcheckReportsAnalyzerFailures(t *testing.T) {
	for _, test := range []struct {
		name, script, want string
		count              int
		absent             []string
	}{
		{
			name: "root cause",
			script: "echo '-: cannot decode export data version 5 (compile)' >&2\n" +
				"echo 'a.go:1:2: undefined: name' >&2\n" +
				"echo 'irrelevant secret' >&2\nexit 1\n",
			want: "cannot decode export data version 5", count: 1,
			absent: []string{"undefined", "irrelevant secret"},
		},
		{
			name: "control characters",
			script: "printf '%s\\033[31m%s\\n' '-: broken ' 'red' >&2\n" +
				"exit 1\n",
			want: "broken", count: 1, absent: []string{"\x1b"},
		},
		{
			name: "silent failure", script: "exit 1\n",
			want: "staticcheck failed; findings may be incomplete", count: 1,
		},
		{
			name:   "ordinary finding",
			script: "echo 'a.go:1:2: problem (SA1000)'\nexit 1\n",
			want:   "a.go:1:2: problem (SA1000)", count: 1,
			absent: []string{"could not analyze", "failed"},
		},
		{
			name:   "successful warning",
			script: "echo 'a warning' >&2\necho '-: warning' >&2\nexit 0\n",
			count:  0,
		},
		{
			name:   "compile without root",
			script: "echo 'a.go:1:2: undefined: name (compile)'\nexit 1\n",
			want:   "staticcheck failed; findings may be incomplete", count: 2,
		},
		{
			name:   "compile without suffix",
			script: "echo 'a.go:1:2: undefined: name'\nexit 1\n",
			want:   "staticcheck failed; findings may be incomplete", count: 2,
		},
		{
			name:   "failed with finding",
			script: "echo 'a.go:1:2: problem (SA1000)'\nexit 2\n",
			want:   "staticcheck failed; findings may be incomplete", count: 2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			bin := t.TempDir()
			onPath(t, bin)
			executable(t, filepath.Join(bin, "staticcheck"), test.script)
			found, err := (lint.Lint{}).Run(at(t, goFixture(t)))
			if err != nil || len(found) != test.count {
				t.Fatalf("findings %v, error %v; want %d", found, err, test.count)
			}
			all := strings.Join(texts(found), "\n")
			if test.want != "" && !strings.Contains(all, test.want) {
				t.Errorf("missing %q in %q", test.want, all)
			}
			for _, unwanted := range test.absent {
				if strings.Contains(all, unwanted) {
					t.Errorf("unexpected %q in %q", unwanted, all)
				}
			}
			if test.count > 0 {
				if _, _, err := lint.Verdict(found); err == nil {
					t.Error("findings did not fail lint")
				}
			}
		})
	}
}

// A hidden file finding cannot hide a separate analyzer failure.
func TestStaticcheckUnexpectedFailureSurvivesSkip(t *testing.T) {
	bin := t.TempDir()
	onPath(t, bin)
	executable(t, filepath.Join(bin, "staticcheck"),
		"echo 'vendored/a.go:1:2: problem (SA1000)'\n"+
			"echo 'panic: secret' >&2\nexit 1\n")
	found, err := described(t, config.Ruled("skip", "vendored")).
		Run(at(t, goFixture(t)))
	if err != nil || len(found) != 1 ||
		!strings.Contains(found[0].Text(), "staticcheck failed") {
		t.Fatalf("findings %v, error %v", found, err)
	}
	if strings.Contains(found[0].Text(), "secret") {
		t.Fatalf("unstructured output leaked: %s", found[0].Text())
	}
}

func TestStaticcheckSanitizesDisplayedFindings(t *testing.T) {
	bin := t.TempDir()
	onPath(t, bin)
	executable(t, filepath.Join(bin, "staticcheck"),
		"printf 'a.go:1:2: problem \\033[31m (SA1000)\\n'\nexit 1\n")
	found, err := (lint.Lint{}).Run(at(t, goFixture(t)))
	if err != nil || len(found) != 1 {
		t.Fatalf("findings %v, error %v", found, err)
	}
	if strings.Contains(found[0].Text(), "\x1b") ||
		strings.Contains(found[0].String(), "\x1b") {
		t.Fatalf("terminal escape in finding: %q", found[0].String())
	}
}

func TestStaticcheckSkipUsesOriginalPath(t *testing.T) {
	bin := t.TempDir()
	onPath(t, bin)
	path := "odd\u202e"
	executable(t, filepath.Join(bin, "staticcheck"),
		"echo '"+path+"/a.go:1:2: problem (SA1000)'\nexit 1\n")
	found, err := described(t, config.Ruled("skip", path)).
		Run(at(t, goFixture(t)))
	if err != nil || len(found) != 0 {
		t.Fatalf("raw path was not skipped: %v, %v", found, err)
	}
}

// goFixture supplies a module without affecting source-rule findings.
func goFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"),
		[]byte("module example.test/m\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Text-only projects need no Go analyzer. An ignored Go file still counts.
func TestStaticcheckOnlyForGoProjects(t *testing.T) {
	bin := t.TempDir()
	onPath(t, bin)
	executable(t, filepath.Join(bin, "staticcheck"), "exit 2\n")
	dir := t.TempDir()
	found, err := (lint.Lint{}).Run(tracking(t, dir))
	if err != nil || len(found) != 0 {
		t.Fatalf("text project: %v, %v", found, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored.go"),
		[]byte("package ignored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	found, err = (lint.Lint{}).Run(tracking(t, dir))
	if err != nil || len(found) != 1 ||
		!strings.Contains(found[0].Text(), "staticcheck failed") {
		t.Fatalf("ignored Go source: %v, %v", found, err)
	}
	link := filepath.Join(t.TempDir(), "checkout")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	found, err = (lint.Lint{}).Run(tracking(t, link))
	if err != nil || len(found) != 1 ||
		!strings.Contains(found[0].Text(), "staticcheck failed") {
		t.Fatalf("symlinked checkout: %v, %v", found, err)
	}
}

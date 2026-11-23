package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type testEditTerminal struct{ startErr error }

func (t testEditTerminal) Stop() error  { return nil }
func (t testEditTerminal) Start() error { return t.startErr }

func TestResolveEditorFailureKeepsCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX editor fixture")
	}
	for _, startFails := range []bool{false, true} {
		names := map[bool]string{
			false: "editor fails", true: "terminal restart fails",
		}
		t.Run(names[startFails], func(t *testing.T) {
			editor := filepath.Join(t.TempDir(), "editor")
			script := "#!/bin/sh\n" +
				"printf 'operator edit' > \"$1\"\nexit 12\n"
			err := os.WriteFile(editor, []byte(script), 0o700)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("VISUAL", editor)
			var startErr error
			if startFails {
				startErr = errors.New("cannot restart")
			}
			_, err = editCandidate(testEditTerminal{startErr},
				[]byte("original"))
			if err == nil {
				t.Fatal("failure was swallowed")
			}
			_, name, ok := strings.Cut(err.Error(), "kept at ")
			if !ok {
				t.Fatalf("no recovery path: %v", err)
			}
			defer os.Remove(name)
			recovered, readErr := os.ReadFile(name)
			if readErr != nil ||
				string(recovered) != "operator edit" {
				t.Fatalf("recovery %q, %v", recovered, readErr)
			}
		})
	}
}

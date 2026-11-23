package contain_test

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/janearc/game/internal/contain"
	"github.com/janearc/game/internal/count"
)

// a world whose folders cannot be laid is an error, and its folder is
// removed.
func TestAWorldThatCannotBeLaidIsRemoved(t *testing.T) {
	t.Parallel()
	place := t.TempDir()
	broke := errors.New("no room")
	files := NewMockFiles(gomock.NewController(t))
	files.EXPECT().Mkdir(gomock.Any(), gomock.Any()).Return(broke)
	_, err := contain.Make(files, place, nil, where)
	if !errors.Is(err, broke) {
		t.Fatalf("Make returned %v", err)
	}
	if left, _ := os.ReadDir(place); len(left) != count.Nothing {
		t.Errorf("a world that was not laid left %v", left)
	}
}

// a .gitconfig that cannot be written is the error of laying, and the
// world goes too.
func TestAConfigThatCannotBeWrittenIsAnError(t *testing.T) {
	t.Parallel()
	place := t.TempDir()
	broke := errors.New("read-only")
	files := NewMockFiles(gomock.NewController(t))
	files.EXPECT().Mkdir(gomock.Any(), gomock.Any()).Return(nil).Times(folders)
	files.EXPECT().WriteFile(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(broke)
	_, err := contain.Make(files, place, nil, where)
	if !errors.Is(err, broke) {
		t.Fatalf("Make returned %v", err)
	}
	if left, _ := os.ReadDir(place); len(left) != count.Nothing {
		t.Errorf("a world that was not laid left %v", left)
	}
}

// folders is how many a world lays: home, temp and cache. defined by
// the docs.
const folders = 3

// a telemetry folder that cannot be made is the error of laying, and the
// world goes too.
func TestATelemetryFolderThatCannotBeMadeIsAnError(t *testing.T) {
	t.Parallel()
	place := t.TempDir()
	broke := errors.New("no room")
	files := NewMockFiles(gomock.NewController(t))
	files.EXPECT().Mkdir(gomock.Any(), gomock.Any()).Return(nil).Times(folders)
	files.EXPECT().WriteFile(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil)
	files.EXPECT().Mkdir(gomock.Any(), gomock.Any()).Return(broke)
	_, err := contain.Make(files, place, nil, where)
	if !errors.Is(err, broke) {
		t.Fatalf("Make returned %v", err)
	}
	if left, _ := os.ReadDir(place); len(left) != count.Nothing {
		t.Errorf("a world that was not laid left %v", left)
	}
}

// a telemetry mode that cannot be written is the error of laying.
func TestATelemetryModeThatCannotBeWrittenIsAnError(t *testing.T) {
	t.Parallel()
	broke := errors.New("read-only")
	files := NewMockFiles(gomock.NewController(t))
	files.EXPECT().Mkdir(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	files.EXPECT().WriteFile(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil)
	files.EXPECT().WriteFile(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(broke)
	if _, err := contain.Make(files, t.TempDir(), nil, where); !errors.Is(
		err, broke) {
		t.Fatalf("Make returned %v", err)
	}
}

// go in the world is told its telemetry is off, so it writes nothing of
// its own into the run's home, nor after the run has gone.
func TestGoInTheWorldHasTelemetryOff(t *testing.T) {
	t.Parallel()
	world := worldFor(t, []string{"PATH=" + os.Getenv("PATH")})
	cmd := exec.Command("go", "env", "GOTELEMETRY")
	cmd.Env = world.Env(world.Tmp())
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "off" {
		t.Fatalf("go env GOTELEMETRY in the world: %q, %v", out, err)
	}
}

// the anti-test: go in a home with no mode file has telemetry on, at
// least locally, so the test above would see a world that left it on.
func TestAntiGoInABareHomeHasTelemetryOn(t *testing.T) {
	t.Parallel()
	cmd := exec.Command("go", "env", "GOTELEMETRY")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(),
		"GOTOOLCHAIN=local"}
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) == "off" {
		t.Fatalf("go env GOTELEMETRY in a bare home: %q, %v", out, err)
	}
}

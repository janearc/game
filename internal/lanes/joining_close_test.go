package lanes

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/priority"
)

// a priority join that is refused leaves no joining file in the queue's
// folder. This holds the behaviour across the restructuring of publish's
// closes into one; it passes on the code before it as well, and does not
// test that a failed close is said.
func TestARefusedPriorityJoinLeavesNoJoiningFile(t *testing.T) {
	dir := priorityFixture(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	queueDir := filepath.Join(dir, "gpu")
	queue := At(queueDir, Machine()).AtMost(count.One).
		Prioritizing(testPriorityPolicy(t, dir))
	reservation, err := queue.PreparePriority(
		PriorityCommanding(dir, []string{"run", "refused"}))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := priority.Sign(context.Background(),
		reservation.Request(), filepath.Join(dir, "key"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	seat, err := reservation.Join(context.Background(), signature)
	if err != nil {
		t.Fatal(err)
	}
	defer seat.Leave(false)
	if _, err := reservation.Join(context.Background(), signature); err == nil {
		t.Fatal("a replayed approval was accepted")
	}
	left, err := filepath.Glob(filepath.Join(queueDir, joiningLead+"*"))
	if err != nil || len(left) != count.Nothing {
		t.Errorf("a refused join left %v, %v", left, err)
	}
}

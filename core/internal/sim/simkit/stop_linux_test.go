package simkit

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Nothing of a stopped group still runs once Stop returns, however busy it was. SIGSTOP alone is heard only when a process next
// has its turn on a CPU.
func TestStopWaitsUntilItHasStopped(t *testing.T) {
	cmd := exec.Command("sh", "-c", "for i in 1 2 3 4 5 6 7 8 9 10 11 12; do while :; do :; done & done; echo running; wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	group := -cmd.Process.Pid
	t.Cleanup(func() { syscall.Kill(group, syscall.SIGKILL); cmd.Wait() })
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatalf("it said %q, %v", line, err)
	}
	for try := range 5 {
		if err := Stop(group); err != nil {
			t.Fatal(err)
		}
		stats, _ := filepath.Glob("/proc/[0-9]*/stat")
		states := ""
		for _, file := range stats {
			stat, _ := os.ReadFile(file)
			var state string
			var parent, of int
			_, after, _ := strings.Cut(string(stat), ") ")
			if fmt.Sscan(after, &state, &parent, &of); of == -group {
				states += state
			}
		}
		if states != strings.Repeat("T", 13) {
			t.Fatalf("after stop %d the group's processes are %q, want them all stopped", try+1, states)
		}
		if err := syscall.Kill(group, syscall.SIGCONT); err != nil {
			t.Fatal(err)
		}
	}
}

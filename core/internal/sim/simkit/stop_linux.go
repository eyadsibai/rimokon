package simkit

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// stopped says whether each thread of the process has stopped, or of the group when pid is negative. Those that ended don't count.
func stopped(pid int) bool {
	process := strconv.Itoa(pid)
	if pid < 0 {
		process = "[0-9]*"
	}
	threads, _ := filepath.Glob(fmt.Sprintf("/proc/%s/task/*/stat", process))
	for _, file := range threads {
		stat, err := os.ReadFile(file)
		if err != nil {
			continue // it ended meanwhile
		}
		// PID (NAME) STATE PARENT GROUP ...
		rest := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(rest) < 3 || pid < 0 && rest[2] != strconv.Itoa(-pid) {
			continue
		}
		if !strings.Contains("TZX", rest[0]) {
			return false
		}
	}
	return true
}

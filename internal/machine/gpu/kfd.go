package gpu

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var rocmLibMarkers = []string{
	"libamdhip64",
	"libhsa-runtime64",
	"librocblas",
	"librccl",
}

// KFDEvictedMS sums evicted_ms across all readable
// <root>/sys/class/kfd/kfd/proc/*/stats_*/evicted_ms entries.
// It returns (0, false) when the KFD proc directory does not exist, or when
// evicted_ms files exist but none could be read as non-negative integers.
// It returns (sum, true) when the directory exists (including (0, true) when empty).
func KFDEvictedMS(root string) (int64, bool) {
	if root == "" {
		root = "/"
	}
	procDir := filepath.Join(root, "sys", "class", "kfd", "kfd", "proc")
	info, err := os.Stat(procDir)
	if err != nil || !info.IsDir() {
		return 0, false
	}
	matches, err := filepath.Glob(filepath.Join(procDir, "*", "stats_*", "evicted_ms"))
	if err != nil {
		return 0, true
	}
	return sumEvictedMS(matches)
}

// KFDEvictedMSForPID sums evicted_ms across all readable
// <root>/sys/class/kfd/kfd/proc/<pid>/stats_*/evicted_ms entries.
// It returns (0, false) when pid <= 0, the directory does not exist, or when
// evicted_ms files exist but none could be read as non-negative integers.
func KFDEvictedMSForPID(root string, pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	if root == "" {
		root = "/"
	}
	procDir := filepath.Join(root, "sys", "class", "kfd", "kfd", "proc", strconv.Itoa(pid))
	info, err := os.Stat(procDir)
	if err != nil || !info.IsDir() {
		return 0, false
	}
	matches, err := filepath.Glob(filepath.Join(procDir, "stats_*", "evicted_ms"))
	if err != nil {
		return 0, true
	}
	return sumEvictedMS(matches)
}

func sumEvictedMS(matches []string) (int64, bool) {
	var total int64
	readable := 0
	for _, path := range matches {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		if err != nil || v < 0 {
			continue
		}
		readable++
		total += v
	}
	if len(matches) > 0 && readable == 0 {
		return 0, false
	}
	return total, true
}

// ZeroROCmMaps checks whether <root>/proc/<pid>/maps contains any loaded
// ROCm runtime library (libamdhip64, libhsa-runtime64, librocblas, librccl).
// It returns (false, false) when pid <= 0 or the maps file is unreadable.
// When readable, it returns (true, true) if none are mapped, or (false, true)
// if any marker is found.
func ZeroROCmMaps(root string, pid int) (bool, bool) {
	if pid <= 0 {
		return false, false
	}
	if root == "" {
		root = "/"
	}
	data, err := os.ReadFile(filepath.Join(root, "proc", strconv.Itoa(pid), "maps"))
	if err != nil {
		return false, false
	}
	text := string(data)
	for _, marker := range rocmLibMarkers {
		if strings.Contains(text, marker) {
			return false, true
		}
	}
	return true, true
}

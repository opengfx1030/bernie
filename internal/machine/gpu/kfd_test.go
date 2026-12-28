package gpu

import (
	"testing"

	"github.com/opengfx1030/bernie/internal/support/fixture"
)

func TestKFDEvictedMS(t *testing.T) {
	// Missing proc dir -> (0, false).
	empty := t.TempDir()
	if got, ok := KFDEvictedMS(empty); ok || got != 0 {
		t.Fatalf("missing KFD proc: got (%d, %v), want (0, false)", got, ok)
	}

	// Present but empty proc dir -> (0, true).
	noEntries := t.TempDir()
	fixture.Write(t, noEntries, map[string]string{
		"sys/class/kfd/kfd/proc/.keep": "",
	})
	if got, ok := KFDEvictedMS(noEntries); !ok || got != 0 {
		t.Fatalf("empty KFD proc: got (%d, %v), want (0, true)", got, ok)
	}

	// Matches present but none readable as non-negative ints -> (0, false).
	allBad := t.TempDir()
	fixture.Write(t, allBad, map[string]string{
		"sys/class/kfd/kfd/proc/100/stats_0/evicted_ms": "bad\n",
		"sys/class/kfd/kfd/proc/100/stats_1/evicted_ms": "-5\n",
	})
	if got, ok := KFDEvictedMS(allBad); ok || got != 0 {
		t.Fatalf("all bad evicted_ms: got (%d, %v), want (0, false)", got, ok)
	}

	// Multiple entries summed; malformed and negative entries skipped.
	root := t.TempDir()
	fixture.Write(t, root, map[string]string{
		"sys/class/kfd/kfd/proc/100/stats_0/evicted_ms": "12\n",
		"sys/class/kfd/kfd/proc/100/stats_1/evicted_ms": "30\n",
		"sys/class/kfd/kfd/proc/200/stats_0/evicted_ms": "bad\n",
		"sys/class/kfd/kfd/proc/200/stats_1/evicted_ms": "-7\n",
		"sys/class/kfd/kfd/proc/200/stats_2/evicted_ms": "8",
	})
	if got, ok := KFDEvictedMS(root); !ok || got != 50 {
		t.Fatalf("summed KFD evicted_ms: got (%d, %v), want (50, true)", got, ok)
	}

	// Per-PID helper.
	if got, ok := KFDEvictedMSForPID(root, 0); ok || got != 0 {
		t.Errorf("pid 0: got (%d, %v), want (0, false)", got, ok)
	}
	if got, ok := KFDEvictedMSForPID(root, 999); ok || got != 0 {
		t.Errorf("missing pid: got (%d, %v), want (0, false)", got, ok)
	}
	if got, ok := KFDEvictedMSForPID(root, 100); !ok || got != 42 {
		t.Errorf("pid 100: got (%d, %v), want (42, true)", got, ok)
	}
	if got, ok := KFDEvictedMSForPID(root, 200); !ok || got != 8 {
		t.Errorf("pid 200: got (%d, %v), want (8, true)", got, ok)
	}
}

func TestZeroROCmMaps(t *testing.T) {
	root := t.TempDir()
	fixture.Write(t, root, map[string]string{
		"proc/100/maps": "7f0000-7f1000 r-xp 00000000 00:00 0 /usr/lib/libc.so.6\n",
		"proc/200/maps": "7f0000-7f1000 r-xp 00000000 00:00 0 /opt/rocm/lib/libamdhip64.so.6\n",
		"proc/300/maps": "7f0000-7f1000 r-xp 00000000 00:00 0 /opt/rocm/lib/libhsa-runtime64.so.1\n",
		"proc/400/maps": "7f0000-7f1000 r-xp 00000000 00:00 0 /opt/rocm/lib/librocblas.so.4\n",
		"proc/500/maps": "7f0000-7f1000 r-xp 00000000 00:00 0 /opt/rocm/lib/librccl.so.1\n",
	})

	if zero, ok := ZeroROCmMaps(root, 0); ok || zero {
		t.Errorf("pid 0: got (%v, %v), want (false, false)", zero, ok)
	}
	if zero, ok := ZeroROCmMaps(root, -5); ok || zero {
		t.Errorf("pid -5: got (%v, %v), want (false, false)", zero, ok)
	}
	if zero, ok := ZeroROCmMaps(root, 999); ok || zero {
		t.Errorf("missing maps: got (%v, %v), want (false, false)", zero, ok)
	}
	if zero, ok := ZeroROCmMaps(root, 100); !ok || !zero {
		t.Errorf("clean maps: got (%v, %v), want (true, true)", zero, ok)
	}
	for _, pid := range []int{200, 300, 400, 500} {
		if zero, ok := ZeroROCmMaps(root, pid); !ok || zero {
			t.Errorf("pid %d with ROCm lib: got (%v, %v), want (false, true)", pid, zero, ok)
		}
	}
}

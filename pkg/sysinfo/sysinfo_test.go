package sysinfo

import "testing"

func TestCollectSystemSnapshot(t *testing.T) {
	snap := Collect()
	if snap.Hostname == "" {
		t.Fatalf("expected non-empty hostname")
	}
	if snap.CPUs <= 0 {
		t.Fatalf("expected CPUs > 0, got %d", snap.CPUs)
	}
	if snap.MemTotalGB <= 0 {
		t.Fatalf("expected MemTotalGB > 0, got %f", snap.MemTotalGB)
	}
	if len(snap.Mounts) == 0 {
		t.Fatalf("expected at least one mount (/)")
	}
}

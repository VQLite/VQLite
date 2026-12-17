package utils

import "testing"

func TestHardwareHelpersReturnNonNegativeValues(t *testing.T) {
	if GetCpuCount() <= 0 {
		t.Fatalf("GetCpuCount() = %d, want positive", GetCpuCount())
	}
	_ = GetAvailableMemory()
	if got := GetCpuUsage(); got < 0 {
		t.Fatalf("GetCpuUsage() = %f, want non-negative", got)
	}
}

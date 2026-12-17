package utils

import "testing"

func TestSliceContains(t *testing.T) {
	if !SliceContains([]string{"a", "b"}, "b") {
		t.Fatal("expected slice to contain b")
	}
	if SliceContains([]string{"a", "b"}, "c") {
		t.Fatal("did not expect slice to contain c")
	}
}

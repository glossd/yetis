package common

import "testing"

func TestTruncate(t *testing.T) {
	if "12..." != Truncate("123", 2, "...") {
		t.Error("Truncate failed")
	}
}

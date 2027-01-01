package main

import (
	"fmt"
	"testing"
	"time"
)

func TestActivityLogKeepsLast50(t *testing.T) {
	var log ActivityLog
	start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 70; i++ {
		log.Add(start.Add(time.Duration(i)*time.Second), fmt.Sprintf("action %d", i), "Pixel 8")
	}
	entries := log.Entries()
	if len(entries) != MaxActivity {
		t.Fatalf("len = %d, want %d", len(entries), MaxActivity)
	}
	if entries[0].Action != "action 69" {
		t.Fatalf("newest = %q", entries[0].Action)
	}
	if entries[len(entries)-1].Action != "action 20" {
		t.Fatalf("oldest kept = %q", entries[len(entries)-1].Action)
	}
	line := entries[0].Line()
	if line == "" || line[:8] != "12:01:09" {
		t.Fatalf("line = %q", line)
	}
}

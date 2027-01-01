package main

import (
	"fmt"
	"sync"
	"time"
)

// MaxActivity is how many recent entries the tray keeps in memory.
const MaxActivity = 50

// ActivityEntry is one line of the tray activity log.
type ActivityEntry struct {
	At     time.Time
	Action string
	Device string
}

// ActivityLog is a small fixed-size list of recent actions. It never grows
// past MaxActivity entries.
type ActivityLog struct {
	mu      sync.Mutex
	entries []ActivityEntry
}

// Add records an action. The newest entry is at the end of the list.
func (l *ActivityLog) Add(now time.Time, action, device string) {
	if action == "" {
		return
	}
	if device == "" {
		device = "unknown"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, ActivityEntry{At: now, Action: action, Device: device})
	if len(l.entries) > MaxActivity {
		l.entries = append([]ActivityEntry(nil), l.entries[len(l.entries)-MaxActivity:]...)
	}
}

// Entries returns the log newest first.
func (l *ActivityLog) Entries() []ActivityEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]ActivityEntry, 0, len(l.entries))
	for i := len(l.entries) - 1; i >= 0; i-- {
		out = append(out, l.entries[i])
	}
	return out
}

// Line formats one entry for the tray menu.
func (e ActivityEntry) Line() string {
	return fmt.Sprintf("%s  %s  (%s)", e.At.Local().Format("15:04:05"), e.Action, e.Device)
}

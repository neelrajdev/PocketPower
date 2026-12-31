package store

import (
	"strings"
	"testing"

	"pocketpower/agent/internal/auth"
)

func TestLoadEmptyAndAdd(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 0 {
		t.Fatal("new store is not empty")
	}
	dev, err := s.AddDevice("  Pixel\n8  ")
	if err != nil {
		t.Fatal(err)
	}
	if dev.Name != "Pixel8" {
		t.Fatalf("name was not cleaned: %q", dev.Name)
	}
	if _, err := auth.DecodeKey(dev.Key); err != nil {
		t.Fatal("added device has a bad key")
	}

	// Reload from disk: the device must still be there with the same key.
	s2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	list := s2.List()
	if len(list) != 1 || list[0].ID != dev.ID || list[0].Key != dev.Key {
		t.Fatalf("device did not survive reload: %+v", list)
	}
	key, ok := s2.Key(dev.ID)
	if !ok || len(key) != 32 {
		t.Fatal("key lookup failed after reload")
	}
	if _, ok := s2.Key("unknown"); ok {
		t.Fatal("unknown device has a key")
	}
}

func TestRemoveAndLimit(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := 0; i < MaxDevices; i++ {
		d, err := s.AddDevice("Phone")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	if _, err := s.AddDevice("Phone"); err != ErrFull {
		t.Fatalf("expected ErrFull, got %v", err)
	}
	if !s.RemoveDevice(ids[0]) {
		t.Fatal("remove failed")
	}
	if s.RemoveDevice(ids[0]) {
		t.Fatal("removed the same device twice")
	}
	if len(s.List()) != MaxDevices-1 {
		t.Fatalf("wrong count after remove: %d", len(s.List()))
	}
	if _, ok := s.Key(ids[0]); ok {
		t.Fatal("unpaired device still has a key")
	}
}

func TestBrokenFileIsSetAside(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFile(s.Path(), "{not json"); err != nil {
		t.Fatal(err)
	}
	s2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.List()) != 0 {
		t.Fatal("broken file produced devices")
	}
}

func TestCleanName(t *testing.T) {
	if got := cleanName(""); got != "Android phone" {
		t.Fatalf("empty name gave %q", got)
	}
	long := strings.Repeat("x", 100)
	if got := cleanName(long); len([]rune(got)) != 40 {
		t.Fatalf("long name was not cut: %d", len(got))
	}
}

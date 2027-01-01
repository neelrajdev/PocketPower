// Package store keeps the list of paired phones in a small JSON file on disk.
// No cloud account and no external service is involved.
package store

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pocketpower/agent/internal/auth"
)

// MaxDevices caps how many phones can be paired at the same time.
const MaxDevices = 8

// ErrFull is returned when too many phones are already paired.
var ErrFull = errors.New("too many paired phones")

// Device is one paired phone.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Key      string    `json:"key"` // base64 of 32 random bytes
	PairedAt time.Time `json:"paired_at"`
}

type fileData struct {
	DeviceList []Device `json:"devices"`
	// ScriptKey is the key local scripts use to call POST /v1/ping.
	ScriptKey string `json:"script_key,omitempty"`
}

// Store is safe for concurrent use.
type Store struct {
	mu        sync.RWMutex
	path      string
	devices   []Device
	scriptKey string
	commands  []CustomCommand
}

// DefaultDir returns the folder for the state file.
// PP_STATE_DIR overrides it, which is handy for tests.
func DefaultDir() string {
	if dir := os.Getenv("PP_STATE_DIR"); dir != "" {
		return dir
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = "."
	}
	return filepath.Join(base, "PocketPower")
}

// Load reads the state file from dir. A missing file is not an error.
func Load(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "state.json")}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	} else {
		var data fileData
		if err := json.Unmarshal(raw, &data); err != nil {
			// Keep the broken file out of the way and start clean.
			_ = os.Rename(s.path, s.path+".broken")
		} else {
			s.scriptKey = data.ScriptKey
			for _, d := range data.DeviceList {
				if d.ID == "" {
					continue
				}
				if _, err := auth.DecodeKey(d.Key); err != nil {
					continue
				}
				s.devices = append(s.devices, d)
			}
		}
	}
	if _, err := auth.DecodeKey(s.scriptKey); err != nil {
		s.scriptKey, err = auth.NewDeviceKey()
		if err != nil {
			return nil, err
		}
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	if err := s.loadCommandsLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

// ScriptKey returns the key local scripts use for POST /v1/ping.
func (s *Store) ScriptKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.scriptKey
}

// CheckScriptKey compares a caller's key with the stored script key in
// constant time.
func (s *Store) CheckScriptKey(in string) bool {
	want := s.ScriptKey()
	if len(want) == 0 || len(in) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(in), []byte(want)) == 1
}

// DeviceName returns the saved name of a paired phone, or "" when unknown.
func (s *Store) DeviceName(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, d := range s.devices {
		if d.ID == id {
			return d.Name
		}
	}
	return ""
}

func randomID() (string, error) {
	return auth.NewDeviceID()
}

// Path returns the state file path.
func (s *Store) Path() string { return s.path }

// List returns a copy of the paired devices.
func (s *Store) List() []Device {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Device, len(s.devices))
	copy(out, s.devices)
	return out
}

// Key returns the raw device key for a device ID.
func (s *Store) Key(id string) ([]byte, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, d := range s.devices {
		if d.ID == id {
			key, err := auth.DecodeKey(d.Key)
			if err != nil {
				return nil, false
			}
			return key, true
		}
	}
	return nil, false
}

// AddDevice creates a new paired device with a fresh key and saves the file.
func (s *Store) AddDevice(name string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.devices) >= MaxDevices {
		return Device{}, ErrFull
	}
	key, err := auth.NewDeviceKey()
	if err != nil {
		return Device{}, err
	}
	id, err := auth.NewDeviceID()
	if err != nil {
		return Device{}, err
	}
	dev := Device{ID: id, Name: cleanName(name), Key: key, PairedAt: time.Now().UTC()}
	s.devices = append(s.devices, dev)
	if err := s.saveLocked(); err != nil {
		s.devices = s.devices[:len(s.devices)-1]
		return Device{}, err
	}
	return dev, nil
}

// RemoveDevice unpairs a phone. It reports whether the ID was found.
func (s *Store) RemoveDevice(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.devices {
		if d.ID == id {
			s.devices = append(s.devices[:i], s.devices[i+1:]...)
			if err := s.saveLocked(); err != nil {
				return false
			}
			return true
		}
	}
	return false
}

func (s *Store) saveLocked() error {
	data := fileData{DeviceList: s.devices, ScriptKey: s.scriptKey}
	if data.DeviceList == nil {
		data.DeviceList = []Device{}
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func cleanName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if r >= 0x20 && r != 0x7f {
			b.WriteRune(r)
		}
		if b.Len() >= 80 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		out = "Android phone"
	}
	runes := []rune(out)
	if len(runes) > 40 {
		out = string(runes[:40])
	}
	return out
}

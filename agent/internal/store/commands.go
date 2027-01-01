package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// MaxCommands caps how many custom buttons the tray can define.
const MaxCommands = 20

// Limits for one custom command.
const (
	MaxCommandName = 40
	MaxCommandLine = 512
)

var (
	// ErrCommandsFull is returned when MaxCommands buttons already exist.
	ErrCommandsFull = errors.New("too many custom commands")
	// ErrInvalidCommand is returned for a bad name or command line.
	ErrInvalidCommand = errors.New("invalid custom command")
)

// CustomCommand is one phone button defined in the tray. The command runs
// hidden on the laptop through cmd.exe.
type CustomCommand struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Command string `json:"command"`
}

type commandFile struct {
	Commands []CustomCommand `json:"commands"`
}

// CommandsPath returns the path of the commands.json file.
func (s *Store) CommandsPath() string {
	return filepath.Join(filepath.Dir(s.path), "commands.json")
}

// cleanCommandName trims the name and checks it is 1..40 printable runes.
func cleanCommandName(name string) (string, error) {
	out := strings.TrimSpace(name)
	if !utf8.ValidString(out) {
		return "", ErrInvalidCommand
	}
	n := utf8.RuneCountInString(out)
	if n == 0 || n > MaxCommandName {
		return "", ErrInvalidCommand
	}
	for _, r := range out {
		if r < 0x20 || r == 0x7f {
			return "", ErrInvalidCommand
		}
	}
	return out, nil
}

// cleanCommandLine trims the command and checks it is 1..512 bytes with no
// control characters (so it stays one visible line in the editor).
func cleanCommandLine(command string) (string, error) {
	out := strings.TrimSpace(command)
	if !utf8.ValidString(out) || len(out) == 0 || len(out) > MaxCommandLine {
		return "", ErrInvalidCommand
	}
	for _, r := range out {
		if r < 0x20 || r == 0x7f {
			return "", ErrInvalidCommand
		}
	}
	return out, nil
}

// ValidateCommand cleans a name and a command line and reports whether they
// are allowed.
func ValidateCommand(name, command string) (CustomCommand, error) {
	n, err := cleanCommandName(name)
	if err != nil {
		return CustomCommand{}, err
	}
	c, err := cleanCommandLine(command)
	if err != nil {
		return CustomCommand{}, err
	}
	return CustomCommand{Name: n, Command: c}, nil
}

// loadCommandsLocked reads commands.json. A missing or broken file gives an
// empty list; a broken file is renamed so the user can look at it.
func (s *Store) loadCommandsLocked() error {
	path := s.CommandsPath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.commands = nil
			return s.writeCommandsLocked()
		}
		return err
	}
	var data commandFile
	if err := json.Unmarshal(raw, &data); err != nil {
		_ = os.Rename(path, path+".broken")
		s.commands = nil
		return s.writeCommandsLocked()
	}
	seen := map[string]bool{}
	out := make([]CustomCommand, 0, len(data.Commands))
	changed := false
	for _, c := range data.Commands {
		clean, err := ValidateCommand(c.Name, c.Command)
		if err != nil {
			changed = true
			continue
		}
		id := strings.TrimSpace(c.ID)
		if len(id) < 8 || len(id) > 32 || !isHex(id) {
			newID, _ := randomID()
			id = newID
			changed = true
		}
		if seen[id] {
			newID, _ := randomID()
			id = newID
			changed = true
		}
		seen[id] = true
		clean.ID = id
		out = append(out, clean)
		if len(out) == MaxCommands {
			if len(data.Commands) > MaxCommands {
				changed = true
			}
			break
		}
	}
	s.commands = out
	if changed {
		return s.writeCommandsLocked()
	}
	return nil
}

// ReloadCommands reads commands.json again, for example after the user saved
// it in Notepad.
func (s *Store) ReloadCommands() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadCommandsLocked()
}

// Commands returns a copy of the custom buttons.
func (s *Store) Commands() []CustomCommand {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]CustomCommand, len(s.commands))
	copy(out, s.commands)
	return out
}

// Command returns one custom button by ID.
func (s *Store) Command(id string) (CustomCommand, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.commands {
		if c.ID == id {
			return c, true
		}
	}
	return CustomCommand{}, false
}

// AddCommand validates and saves a new custom button.
func (s *Store) AddCommand(name, command string) (CustomCommand, error) {
	c, err := ValidateCommand(name, command)
	if err != nil {
		return CustomCommand{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.commands) >= MaxCommands {
		return CustomCommand{}, ErrCommandsFull
	}
	id, err := randomID()
	if err != nil {
		return CustomCommand{}, err
	}
	c.ID = id
	s.commands = append(s.commands, c)
	if err := s.writeCommandsLocked(); err != nil {
		s.commands = s.commands[:len(s.commands)-1]
		return CustomCommand{}, err
	}
	return c, nil
}

// UpdateCommand changes the name and command of an existing button.
func (s *Store) UpdateCommand(id, name, command string) error {
	c, err := ValidateCommand(name, command)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.commands {
		if s.commands[i].ID == id {
			old := s.commands[i]
			s.commands[i].Name = c.Name
			s.commands[i].Command = c.Command
			if err := s.writeCommandsLocked(); err != nil {
				s.commands[i] = old
				return err
			}
			return nil
		}
	}
	return ErrInvalidCommand
}

// RemoveCommand deletes a custom button. It reports whether the ID was found.
func (s *Store) RemoveCommand(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.commands {
		if c.ID == id {
			old := append([]CustomCommand(nil), s.commands...)
			s.commands = append(s.commands[:i], s.commands[i+1:]...)
			if err := s.writeCommandsLocked(); err != nil {
				s.commands = old
				return false
			}
			return true
		}
	}
	return false
}

func (s *Store) writeCommandsLocked() error {
	data := commandFile{Commands: s.commands}
	if data.Commands == nil {
		data.Commands = []CustomCommand{}
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	path := s.CommandsPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func isHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return s != ""
}

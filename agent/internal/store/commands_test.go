package store

import (
	"os"
	"strings"
	"testing"
)

func TestValidateCommand(t *testing.T) {
	good := []struct{ name, cmd string }{
		{"Sleep PC", `shutdown /s /t 0`},
		{"Build", `npm run build & echo done`},
		{"Music", `start spotify`},
		{strings.Repeat("n", MaxCommandName), "echo ok"},
		{"Long", `"C:\Program Files\App\app.exe" --run`},
	}
	for _, g := range good {
		c, err := ValidateCommand(g.name, g.cmd)
		if err != nil {
			t.Errorf("ValidateCommand(%q, %q) failed: %v", g.name, g.cmd, err)
		}
		if c.Name == "" || c.Command == "" {
			t.Errorf("empty result for %q", g.name)
		}
	}
	bad := []struct{ name, cmd string }{
		{"", "echo hi"},
		{"   ", "echo hi"},
		{strings.Repeat("n", MaxCommandName+1), "echo hi"},
		{"Bad\x00Name", "echo hi"},
		{"Bad\nName", "echo hi"},
		{"Name", ""},
		{"Name", "   "},
		{"Name", "echo hi\nwhoami"},
		{"Name", "echo hi\rwhoami"},
		{"Name", "echo \x00"},
		{"Name", "echo " + strings.Repeat("x", MaxCommandLine)},
	}
	for _, b := range bad {
		if _, err := ValidateCommand(b.name, b.cmd); err == nil {
			t.Errorf("ValidateCommand(%q, %q) should fail", b.name, b.cmd)
		}
	}
}

func TestCommandsAddEditRemove(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.AddCommand("  Build  ", "  npm run build  ")
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Build" || c.Command != "npm run build" || c.ID == "" {
		t.Fatalf("bad command: %+v", c)
	}
	if _, err := s.AddCommand("Bad", "line\nbreak"); err == nil {
		t.Fatal("bad command accepted")
	}
	if err := s.UpdateCommand(c.ID, "Build app", "npm run build --prod"); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Command(c.ID); !ok || got.Name != "Build app" || got.Command != "npm run build --prod" {
		t.Fatalf("update failed: %+v", got)
	}
	if err := s.UpdateCommand("deadbeefdeadbeef", "X", "echo x"); err == nil {
		t.Fatal("update of unknown ID succeeded")
	}

	// Reload from disk.
	s2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	list := s2.Commands()
	if len(list) != 1 || list[0].ID != c.ID || list[0].Name != "Build app" {
		t.Fatalf("commands did not survive reload: %+v", list)
	}
	if !s2.RemoveCommand(c.ID) {
		t.Fatal("remove failed")
	}
	if s2.RemoveCommand(c.ID) {
		t.Fatal("removed twice")
	}
	if len(s2.Commands()) != 0 {
		t.Fatal("command still listed")
	}
}

func TestCommandsLimit(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxCommands; i++ {
		if _, err := s.AddCommand("Cmd", "echo ok"); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	if _, err := s.AddCommand("Extra", "echo no"); err != ErrCommandsFull {
		t.Fatalf("expected ErrCommandsFull, got %v", err)
	}
	if len(s.Commands()) != MaxCommands {
		t.Fatalf("count = %d", len(s.Commands()))
	}
}

func TestCommandsFileEditAndBrokenFile(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The user edits commands.json by hand in Notepad: no IDs, one bad entry.
	content := `{"commands":[
		{"name":"Good","command":"echo good"},
		{"name":"","command":"echo no name"},
		{"name":"Bad line","command":"echo one\ntwo"},
		{"name":"Also good","command":"echo two"}
	]}`
	if err := writeFile(s.CommandsPath(), content); err != nil {
		t.Fatal(err)
	}
	if err := s.ReloadCommands(); err != nil {
		t.Fatal(err)
	}
	list := s.Commands()
	if len(list) != 2 || list[0].Name != "Good" || list[1].Name != "Also good" {
		t.Fatalf("file edit: %+v", list)
	}
	if list[0].ID == "" || list[0].ID == list[1].ID {
		t.Fatalf("IDs not assigned: %+v", list)
	}
	// A broken file gives an empty list and is kept aside.
	if err := writeFile(s.CommandsPath(), "{not json"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReloadCommands(); err != nil {
		t.Fatal(err)
	}
	if len(s.Commands()) != 0 {
		t.Fatal("broken file gave commands")
	}
	if _, err := os.Stat(s.CommandsPath() + ".broken"); err != nil {
		t.Fatal("broken file was not kept aside")
	}
}

func TestScriptKeySurvivesReload(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := s.ScriptKey()
	if key == "" {
		t.Fatal("no script key")
	}
	if !s.CheckScriptKey(key) || s.CheckScriptKey("wrong") || s.CheckScriptKey("") {
		t.Fatal("script key check is wrong")
	}
	s2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s2.ScriptKey() != key {
		t.Fatal("script key changed after reload")
	}
}

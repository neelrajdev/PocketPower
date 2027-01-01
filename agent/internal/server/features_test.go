package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func (e *testEnv) command(action string, extra map[string]any) (int, map[string]any) {
	e.t.Helper()
	req := map[string]any{"action": action}
	for k, v := range extra {
		req[k] = v
	}
	raw, _ := json.Marshal(req)
	body := string(raw)
	return e.do("POST", "/v1/command", body, signedHeaders(e.devID, e.key, "POST", "/v1/command", body))
}

func (e *testEnv) waitCall(want string) {
	e.t.Helper()
	select {
	case got := <-e.power.done:
		if got != want {
			e.t.Fatalf("ran %s, want %s", got, want)
		}
	case <-time.After(time.Second):
		e.t.Fatalf("%s did not run", want)
	}
}

func (e *testEnv) expectNoCall() {
	e.t.Helper()
	select {
	case got := <-e.power.done:
		e.t.Fatalf("unexpected action ran: %s", got)
	case <-time.After(120 * time.Millisecond):
	}
}

type fakeStats struct{}

func (fakeStats) Stats() Stats {
	return Stats{BatteryPercent: 77, Charging: true, BatteryPresent: true, CPUPercent: 12, DiskFreeMB: 5000, DiskTotalMB: 20000}
}

func TestNewCommandsRunAndLog(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	var mu sync.Mutex
	var logged []string
	e.srv.cfg.Log = func(action, device string) {
		mu.Lock()
		logged = append(logged, action+"|"+device)
		mu.Unlock()
	}
	e.srv.cfg.Stats = fakeStats{}

	status, out := e.command(ActionLock, nil)
	if status != http.StatusOK || out["ok"] != true {
		t.Fatalf("lock: %d %v", status, out)
	}
	e.waitCall(ActionLock)

	if status, out = e.command(ActionMute, nil); status != http.StatusOK {
		t.Fatalf("mute: %d %v", status, out)
	}
	e.waitCall(ActionMute)

	// Lock and mute: lock first, then mute.
	if status, out = e.command(ActionLockMute, nil); status != http.StatusOK {
		t.Fatalf("lock_mute: %d %v", status, out)
	}
	e.waitCall(ActionLock)
	e.waitCall(ActionMute)

	for _, m := range []string{ActionPlayPause, ActionNext, ActionVolumeUp, ActionVolumeDown} {
		if status, out = e.command(m, nil); status != http.StatusOK {
			t.Fatalf("%s: %d %v", m, status, out)
		}
		e.waitCall("media:" + m)
	}

	if status, out = e.command(ActionFind, nil); status != http.StatusOK {
		t.Fatalf("find: %d %v", status, out)
	}
	e.waitCall(ActionFind)

	mu.Lock()
	text := strings.Join(logged, "\n")
	mu.Unlock()
	for _, want := range []string{"lock screen|Pixel 8", "mute|Pixel 8", "lock and mute|Pixel 8", "media: play_pause|Pixel 8", "media: volume_down|Pixel 8", "find laptop (beep)|Pixel 8"} {
		if !strings.Contains(text, want) {
			t.Fatalf("log missing %q in:\n%s", want, text)
		}
	}

	// Status carries the laptop numbers.
	status, out = e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	if status != http.StatusOK {
		t.Fatalf("status: %d %v", status, out)
	}
	stats, _ := out["stats"].(map[string]any)
	if stats == nil || stats["battery_percent"] != float64(77) || stats["charging"] != true || stats["cpu_percent"] != float64(12) {
		t.Fatalf("status stats wrong: %v", out["stats"])
	}
}

func TestNewCommandsNeedSignature(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")
	for _, action := range []string{ActionLock, ActionLockMute, ActionFind, ActionPlayPause, ActionVolumeUp, ActionSleepIn, ActionCustom} {
		body := fmt.Sprintf(`{"action":%q,"minutes":15,"id":"deadbeefdeadbeef"}`, action)
		status, _ := e.do("POST", "/v1/command", body, nil)
		if status != http.StatusUnauthorized {
			t.Fatalf("%s without signature: %d", action, status)
		}
	}
	e.expectNoCall()
}

func TestShutdownCancelWindow(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")
	e.srv.cfg.CancelWindow = 150 * time.Millisecond

	status, out := e.command(ActionShutdown, nil)
	if status != http.StatusOK || out["cancel_seconds"] != float64(1) {
		t.Fatalf("shutdown: %d %v", status, out)
	}
	// Status shows the waiting shutdown and the time left.
	status, out = e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	pending, _ := out["pending"].(map[string]any)
	if status != http.StatusOK || pending == nil || pending["action"] != ActionShutdown || pending["seconds_left"].(float64) < 1 {
		t.Fatalf("pending not shown: %d %v", status, out)
	}
	// Cancel stops it.
	status, out = e.command(ActionCancel, nil)
	if status != http.StatusOK || out["cancelled"] != true {
		t.Fatalf("cancel: %d %v", status, out)
	}
	e.expectNoCall()

	// Cancel with nothing waiting is harmless.
	status, out = e.command(ActionCancel, nil)
	if status != http.StatusOK || out["cancelled"] == true {
		t.Fatalf("second cancel: %d %v", status, out)
	}

	// A restart that is not cancelled runs.
	status, out = e.command(ActionRestart, nil)
	if status != http.StatusOK {
		t.Fatalf("restart: %d %v", status, out)
	}
	e.waitCall(ActionRestart)

	// Cancel works while paused.
	e.srv.SetPaused(true)
	if status, _ = e.command(ActionShutdown, nil); status != http.StatusLocked {
		t.Fatalf("shutdown while paused: %d", status)
	}
	e.srv.SetPaused(false)
	// New shutdown replaces the old one; the old must not run.
	status, _ = e.command(ActionShutdown, nil)
	if status != http.StatusOK {
		t.Fatalf("shutdown again: %d", status)
	}
	status, _ = e.command(ActionRestart, nil)
	if status != http.StatusOK {
		t.Fatalf("restart replaces: %d", status)
	}
	e.waitCall(ActionRestart)
	e.expectNoCall()
}

func TestSleepTimer(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	status, out := e.command(ActionSleepIn, map[string]any{"minutes": 15})
	if status != http.StatusOK || out["minutes"] != float64(15) {
		t.Fatalf("sleep_in: %d %v", status, out)
	}
	status, out = e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	timer, _ := out["sleep_timer"].(map[string]any)
	if status != http.StatusOK || timer == nil || timer["minutes"] != float64(15) || timer["seconds_left"].(float64) < 890 {
		t.Fatalf("sleep timer not shown: %d %v", status, out)
	}
	for _, bad := range []int{0, -5, 5, 45, 120} {
		status, out = e.command(ActionSleepIn, map[string]any{"minutes": bad})
		if status != http.StatusBadRequest || out["error"] != "bad_minutes" {
			t.Fatalf("minutes %d: %d %v", bad, status, out)
		}
	}
	status, out = e.command(ActionSleepInCancel, nil)
	if status != http.StatusOK || out["cancelled"] != true {
		t.Fatalf("sleep_in_cancel: %d %v", status, out)
	}
	status, out = e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	if _, has := out["sleep_timer"]; has {
		t.Fatalf("timer still shown after cancel: %v", out)
	}
	if status, out = e.command(ActionSleepInCancel, nil); status != http.StatusOK || out["cancelled"] == true {
		t.Fatalf("second cancel: %d %v", status, out)
	}
	e.expectNoCall()
}

func TestSleepTimerFires(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")
	e.srv.setSleepTimerAt(time.Now().Add(60*time.Millisecond), 15, "Pixel 8")
	select {
	case got := <-e.power.done:
		if got != ActionSleep {
			t.Fatalf("timer ran %s", got)
		}
	case <-time.After(time.Second):
		t.Fatal("sleep timer did not fire")
	}
}

func TestCustomCommands(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	var mu sync.Mutex
	var ran []string
	e.srv.cfg.RunCommand = func(cmd string) error {
		mu.Lock()
		ran = append(ran, cmd)
		mu.Unlock()
		return nil
	}
	cmd, err := e.st.AddCommand("Build", "echo build ok")
	if err != nil {
		t.Fatal(err)
	}

	// Status lists the custom button.
	_, out := e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	list, _ := out["commands"].([]any)
	if len(list) != 1 {
		t.Fatalf("commands in status: %v", out["commands"])
	}
	first, _ := list[0].(map[string]any)
	if first["id"] != cmd.ID || first["name"] != "Build" {
		t.Fatalf("command entry: %v", first)
	}
	// The phone never sees the command line.
	if _, leaked := first["command"]; leaked {
		t.Fatal("status leaked the command line")
	}

	if status, out := e.command(ActionCustom, map[string]any{"id": cmd.ID}); status != http.StatusOK {
		t.Fatalf("custom: %d %v", status, out)
	}
	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		n := len(ran)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("custom command did not run")
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	got := ran[0]
	mu.Unlock()
	if got != "echo build ok" {
		t.Fatalf("ran %q", got)
	}

	// Unknown or removed button.
	if status, out := e.command(ActionCustom, map[string]any{"id": "deadbeefdeadbeef"}); status != http.StatusNotFound || out["error"] != "unknown_command" {
		t.Fatalf("unknown custom: %d %v", status, out)
	}
	e.st.RemoveCommand(cmd.ID)
	if status, out := e.command(ActionCustom, map[string]any{"id": cmd.ID}); status != http.StatusNotFound {
		t.Fatalf("removed custom: %d %v", status, out)
	}
	// Paused refuses custom commands.
	if _, err := e.st.AddCommand("Again", "echo again"); err != nil {
		t.Fatal(err)
	}
	e.srv.SetPaused(true)
	if status, _ := e.command(ActionCustom, map[string]any{"id": cmd.ID}); status != http.StatusLocked {
		t.Fatalf("custom while paused: %d", status)
	}
}

func TestPingEndpoint(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	// No key or wrong key is refused.
	if status, _ := e.do("POST", "/v1/ping", "build done", nil); status != http.StatusUnauthorized {
		t.Fatalf("ping without key: %d", status)
	}
	if status, _ := e.do("POST", "/v1/ping", "build done", map[string]string{HeaderScriptKey: "wrong"}); status != http.StatusUnauthorized {
		t.Fatalf("ping with wrong key: %d", status)
	}
	// The stored key works with a plain body.
	key := e.st.ScriptKey()
	if key == "" {
		t.Fatal("store has no script key")
	}
	status, out := e.do("POST", "/v1/ping", "build done", map[string]string{HeaderScriptKey: key})
	if status != http.StatusOK || out["id"] != float64(1) {
		t.Fatalf("ping: %d %v", status, out)
	}
	// Status shows the ping to the phone.
	_, st := e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	ping, _ := st["ping"].(map[string]any)
	if ping == nil || ping["text"] != "build done" || ping["id"] != float64(1) {
		t.Fatalf("ping not in status: %v", st["ping"])
	}
	// JSON body works too, and control characters are cleaned.
	status, out = e.do("POST", "/v1/ping", `{"text":"line1\nline2"}`, map[string]string{HeaderScriptKey: key})
	if status != http.StatusOK || out["id"] != float64(2) {
		t.Fatalf("json ping: %d %v", status, out)
	}
	_, st = e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	ping, _ = st["ping"].(map[string]any)
	if ping["text"] != "line1 line2" || ping["id"] != float64(2) {
		t.Fatalf("json ping in status: %v", ping)
	}
	// A very long ping is cut to 200 bytes.
	long := strings.Repeat("x", 500)
	e.do("POST", "/v1/ping", long, map[string]string{HeaderScriptKey: key})
	_, st = e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	ping, _ = st["ping"].(map[string]any)
	if len(ping["text"].(string)) != MaxPingText {
		t.Fatalf("long ping length: %d", len(ping["text"].(string)))
	}
}

func TestFileUploadFromPhone(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	upload := func(id, name string, offset int64, chunk []byte, final bool, signed bool) (int, map[string]any) {
		t.Helper()
		h := map[string]string{
			HeaderFileID:   id,
			HeaderFileName: base64.StdEncoding.EncodeToString([]byte(name)),
			HeaderFileOff:  fmt.Sprint(offset),
		}
		if final {
			h[HeaderFileFin] = "1"
		}
		if signed {
			signedH := signedHeaders(e.devID, e.key, "POST", "/v1/file", string(chunk))
			for k, v := range signedH {
				h[k] = v
			}
		}
		req, _ := http.NewRequest("POST", e.http.URL+"/v1/file", bytes.NewReader(chunk))
		for k, v := range h {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// Unsigned upload is refused.
	if status, _ := upload("aabbccdd11223344", "notes.txt", 0, []byte("hello"), true, false); status != http.StatusUnauthorized {
		t.Fatalf("unsigned upload: %d", status)
	}
	// Two chunks.
	if status, out := upload("aabbccdd11223344", "notes.txt", 0, []byte("hello "), false, true); status != http.StatusOK || out["received"] != float64(6) {
		t.Fatalf("chunk 1: %d %v", status, out)
	}
	// Out of order chunk is refused.
	if status, out := upload("aabbccdd11223344", "notes.txt", 10, []byte("x"), true, true); status != http.StatusConflict || out["error"] != "bad_offset" {
		t.Fatalf("out of order: %d %v", status, out)
	}
	status, out := upload("aabbccdd11223344", "notes.txt", 6, []byte("world"), true, true)
	if status != http.StatusOK || out["name"] != "notes.txt" || out["size"] != float64(11) {
		t.Fatalf("final chunk: %d %v", status, out)
	}
	data, err := os.ReadFile(filepath.Join(e.srv.cfg.UploadDir, "notes.txt"))
	if err != nil || string(data) != "hello world" {
		t.Fatalf("file content = %q, err %v", data, err)
	}
	// A file with the same name gets a new name.
	upload("bbccddee11223344", "notes.txt", 0, []byte("second"), true, true)
	if _, err := os.Stat(filepath.Join(e.srv.cfg.UploadDir, "notes (1).txt")); err != nil {
		t.Fatalf("duplicate name not renamed: %v", err)
	}
	// Path tricks are cut to the base name; reserved names are refused.
	upload("ccddeeff11223344", `C:\Windows\evil.exe`, 0, []byte("x"), true, true)
	if _, err := os.Stat(filepath.Join(e.srv.cfg.UploadDir, "evil.exe")); err != nil {
		t.Fatalf("path was not cut to base name: %v", err)
	}
	if status, out := upload("ddeeff0011223344", "CON.txt", 0, []byte("x"), true, true); status != http.StatusBadRequest || out["error"] != "bad_name" {
		t.Fatalf("reserved name: %d %v", status, out)
	}
	if status, _ := upload("not-hex", "ok.txt", 0, []byte("x"), true, true); status != http.StatusBadRequest {
		t.Fatalf("bad id: %d", status)
	}
}

func TestFileDownloadToPhone(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	content := bytes.Repeat([]byte("abcdefgh"), 40000) // 320000 bytes, more than two chunks
	if err := os.WriteFile(filepath.Join(e.srv.cfg.DownloadDir, "report.bin"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.srv.cfg.DownloadDir, ".hidden"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, out := e.do("GET", "/v1/files", "", signedHeaders(e.devID, e.key, "GET", "/v1/files", ""))
	files, _ := out["files"].([]any)
	if status != http.StatusOK || len(files) != 1 {
		t.Fatalf("file list: %d %v", status, out)
	}
	entry := files[0].(map[string]any)
	if entry["name"] != "report.bin" || entry["size"] != float64(len(content)) {
		t.Fatalf("file entry: %v", entry)
	}

	// Unsigned list/download refused.
	if status, _ := e.do("GET", "/v1/files", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unsigned list: %d", status)
	}
	download := func(name string, offset int64, signed bool) (int, []byte, http.Header) {
		t.Helper()
		h := map[string]string{
			HeaderFileName: base64.StdEncoding.EncodeToString([]byte(name)),
			HeaderFileOff:  fmt.Sprint(offset),
		}
		if signed {
			for k, v := range signedHeaders(e.devID, e.key, "GET", "/v1/file", "") {
				h[k] = v
			}
		}
		req, _ := http.NewRequest("GET", e.http.URL+"/v1/file", nil)
		for k, v := range h {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.Bytes(), resp.Header
	}
	if status, _, _ := download("report.bin", 0, false); status != http.StatusUnauthorized {
		t.Fatalf("unsigned download: %d", status)
	}
	var got []byte
	var offset int64
	for {
		status, chunk, hdr := download("report.bin", offset, true)
		if status != http.StatusOK {
			t.Fatalf("download at %d: %d", offset, status)
		}
		if hdr.Get(HeaderFileSize) != fmt.Sprint(len(content)) {
			t.Fatalf("total header = %q", hdr.Get(HeaderFileSize))
		}
		if len(chunk) == 0 {
			break
		}
		if len(chunk) > DownloadChunk {
			t.Fatalf("chunk too large: %d", len(chunk))
		}
		got = append(got, chunk...)
		offset += int64(len(chunk))
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("downloaded %d bytes, want %d", len(got), len(content))
	}
	// At the end the server returns an empty chunk.
	if status, chunk, _ := download("report.bin", int64(len(content)), true); status != http.StatusOK || len(chunk) != 0 {
		t.Fatalf("end chunk: %d %d", status, len(chunk))
	}
	// Missing file and path tricks.
	if status, _, _ := download("missing.bin", 0, true); status != http.StatusNotFound {
		t.Fatalf("missing file: %d", status)
	}
	if status, _, _ := download(`..\..\secret.txt`, 0, true); status != http.StatusNotFound {
		t.Fatalf("path trick: %d", status)
	}
}

func TestCleanFileName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"notes.txt", "notes.txt", true},
		{`C:\Users\me\report.pdf`, "report.pdf", true},
		{"a<b>c:d\"e|f?g*h.txt", "a_b_c_d_e_f_g_h.txt", true},
		{"  spaced.txt  ", "spaced.txt", true},
		{"name. . ", "name", true},
		{"", "", false},
		{"...", "", false},
		{"CON", "", false},
		{"nul.txt", "", false},
		{"COM1.log", "", false},
		{"../evil.sh", "evil.sh", true},
		{strings.Repeat("a", 200) + ".txt", strings.Repeat("a", 120), true},
	}
	for _, c := range cases {
		got, ok := cleanFileName(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("cleanFileName(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

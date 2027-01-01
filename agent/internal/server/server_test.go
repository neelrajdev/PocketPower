package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pocketpower/agent/internal/auth"
	"pocketpower/agent/internal/store"
)

type fakePower struct {
	mu    sync.Mutex
	calls []string
	done  chan string
}

func (f *fakePower) record(a string) error {
	f.mu.Lock()
	f.calls = append(f.calls, a)
	f.mu.Unlock()
	f.done <- a
	return nil
}

func (f *fakePower) Sleep() error    { return f.record(ActionSleep) }
func (f *fakePower) Shutdown() error { return f.record(ActionShutdown) }
func (f *fakePower) Restart() error  { return f.record(ActionRestart) }
func (f *fakePower) Lock() error     { return f.record(ActionLock) }
func (f *fakePower) Mute() error     { return f.record(ActionMute) }
func (f *fakePower) Beep() error     { return f.record(ActionFind) }

func (f *fakePower) MediaKey(key string) error { return f.record("media:" + key) }

type fakeClipboard struct {
	mu   sync.Mutex
	text string
}

func (f *fakeClipboard) SetText(s string) error {
	f.mu.Lock()
	f.text = s
	f.mu.Unlock()
	return nil
}

func (f *fakeClipboard) get() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.text
}

type testEnv struct {
	t       *testing.T
	srv     *Server
	http    *httptest.Server
	power   *fakePower
	clip    *fakeClipboard
	st      *store.Store
	pairing *auth.Pairing
	devID   string
	key     []byte
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	st, err := store.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pair := auth.NewPairing(time.Now(), auth.PairCodeTTL)
	power := &fakePower{done: make(chan string, 4)}
	clip := &fakeClipboard{}
	env := &testEnv{t: t, power: power, clip: clip, st: st, pairing: pair}
	srv := New(Config{
		Power:        power,
		Clipboard:    clip,
		Delay:        time.Millisecond,
		CancelWindow: 40 * time.Millisecond,
		DownloadDir:  t.TempDir(),
		UploadDir:    t.TempDir(),
		Info: func() Info {
			return Info{Name: "TEST-PC", Version: "1.1.0", Port: 47824, Tailscale: "100.64.0.9", IPs: []string{"192.168.1.9"}}
		},
	}, st, pair)
	env.srv = srv
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	env.http = hs
	return env
}

func (e *testEnv) do(method, path, body string, headers map[string]string) (int, map[string]any) {
	e.t.Helper()
	req, err := http.NewRequest(method, e.http.URL+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

// signed returns the auth headers for a device.
func signedHeaders(deviceID string, key []byte, method, path, body string) map[string]string {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce, _ := auth.NewNonce()
	canon := auth.Canonical(deviceID, ts, nonce, method, path, auth.BodyHash([]byte(body)))
	return map[string]string{
		HeaderDevice:    deviceID,
		HeaderTimestamp: ts,
		HeaderNonce:     nonce,
		HeaderSignature: auth.Sign(key, canon),
	}
}

func (e *testEnv) pairPhone(code, name string) {
	e.t.Helper()
	body := fmt.Sprintf(`{"code":%q,"name":%q}`, code, name)
	status, out := e.do("POST", "/v1/pair", body, nil)
	if status != http.StatusOK {
		e.t.Fatalf("pair failed: %d %v", status, out)
	}
	e.devID, _ = out["device_id"].(string)
	key, err := auth.DecodeKey(out["device_key"].(string))
	if err != nil {
		e.t.Fatal(err)
	}
	e.key = key
}

func TestInfoIsPublic(t *testing.T) {
	e := newEnv(t)
	status, out := e.do("GET", "/v1/info", "", nil)
	if status != http.StatusOK || out["name"] != "TEST-PC" || out["protocol"] != auth.Protocol || out["tailscale"] != "100.64.0.9" {
		t.Fatalf("unexpected info: %d %v", status, out)
	}
}

func TestPairWithCode(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())

	// Wrong code first.
	status, out := e.do("POST", "/v1/pair", `{"code":"000001","name":"Pixel"}`, nil)
	if code != "000001" && (status != http.StatusUnauthorized || out["error"] != "bad_code") {
		t.Fatalf("wrong code: %d %v", status, out)
	}

	// A fresh code from the pairing state, so the wrong attempt does not
	// disturb the test.
	code, _ = e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	if len(e.st.List()) != 1 || e.st.List()[0].Name != "Pixel 8" {
		t.Fatalf("device not stored: %+v", e.st.List())
	}
	// The same code cannot be used again.
	status, out = e.do("POST", "/v1/pair", fmt.Sprintf(`{"code":%q,"name":"Other"}`, code), nil)
	if status != http.StatusUnauthorized || out["error"] != "bad_code" {
		t.Fatalf("reused code accepted: %d %v", status, out)
	}
}

func TestCommandsRequireValidSignature(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")
	body := `{"action":"sleep"}`

	// No signature at all.
	status, out := e.do("POST", "/v1/command", body, nil)
	if status != http.StatusUnauthorized || out["error"] != "unauthorized" {
		t.Fatalf("unsigned command: %d %v", status, out)
	}

	// Signed by an unknown device.
	status, out = e.do("POST", "/v1/command", body, signedHeaders("deadbeefdeadbeef", e.key, "POST", "/v1/command", body))
	if status != http.StatusUnauthorized {
		t.Fatalf("unknown device: %d %v", status, out)
	}

	// Signed with the wrong key.
	wrongKey := bytes.Repeat([]byte{7}, 32)
	status, out = e.do("POST", "/v1/command", body, signedHeaders(e.devID, wrongKey, "POST", "/v1/command", body))
	if status != http.StatusUnauthorized {
		t.Fatalf("wrong key: %d %v", status, out)
	}

	// Valid signature, but the body was changed on the way.
	headers := signedHeaders(e.devID, e.key, "POST", "/v1/command", body)
	status, out = e.do("POST", "/v1/command", `{"action":"shutdown"}`, headers)
	if status != http.StatusUnauthorized {
		t.Fatalf("tampered body: %d %v", status, out)
	}

	// Old timestamp outside the allowed skew.
	ts := strconv.FormatInt(time.Now().Add(-auth.MaxClockSkew-time.Minute).Unix(), 10)
	nonce, _ := auth.NewNonce()
	sig := auth.Sign(e.key, auth.Canonical(e.devID, ts, nonce, "POST", "/v1/command", auth.BodyHash([]byte(body))))
	status, out = e.do("POST", "/v1/command", body, map[string]string{
		HeaderDevice: e.devID, HeaderTimestamp: ts, HeaderNonce: nonce, HeaderSignature: sig,
	})
	if status != http.StatusUnauthorized || out["error"] != "clock" {
		t.Fatalf("stale timestamp: %d %v", status, out)
	}

	select {
	case a := <-e.power.done:
		t.Fatalf("power action ran without a valid signature: %s", a)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestCommandActions(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	for _, action := range []string{ActionSleep, ActionRestart, ActionShutdown} {
		body := fmt.Sprintf(`{"action":%q}`, action)
		status, out := e.do("POST", "/v1/command", body, signedHeaders(e.devID, e.key, "POST", "/v1/command", body))
		if status != http.StatusOK || out["ok"] != true {
			t.Fatalf("%s: %d %v", action, status, out)
		}
		select {
		case got := <-e.power.done:
			if got != action {
				t.Fatalf("ran %s, want %s", got, action)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s did not run", action)
		}
	}
}

func TestCommandRejectsOtherActions(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")
	for _, action := range []string{"hibernate", "wake", "format_disk", "SLEEP NOW", ""} {
		body := fmt.Sprintf(`{"action":%q}`, action)
		status, out := e.do("POST", "/v1/command", body, signedHeaders(e.devID, e.key, "POST", "/v1/command", body))
		if status != http.StatusBadRequest || out["error"] != "bad_action" {
			t.Fatalf("action %q: %d %v", action, status, out)
		}
	}
	select {
	case a := <-e.power.done:
		t.Fatalf("action ran: %s", a)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestReplayIsBlocked(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")
	body := `{"action":"sleep"}`
	headers := signedHeaders(e.devID, e.key, "POST", "/v1/command", body)
	if status, out := e.do("POST", "/v1/command", body, headers); status != http.StatusOK {
		t.Fatalf("first request: %d %v", status, out)
	}
	status, out := e.do("POST", "/v1/command", body, headers)
	if status != http.StatusUnauthorized || out["error"] != "replay" {
		t.Fatalf("replay accepted: %d %v", status, out)
	}
	<-e.power.done
	select {
	case a := <-e.power.done:
		t.Fatalf("replayed request ran the action: %s", a)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestPausedRefusesCommands(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")
	e.srv.SetPaused(true)

	body := `{"action":"sleep"}`
	status, out := e.do("POST", "/v1/command", body, signedHeaders(e.devID, e.key, "POST", "/v1/command", body))
	if status != http.StatusLocked || out["error"] != "paused" {
		t.Fatalf("command while paused: %d %v", status, out)
	}
	// Status still answers, so the phone can say "Paused".
	status, out = e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	if status != http.StatusOK || out["paused"] != true || out["name"] != "TEST-PC" {
		t.Fatalf("status while paused: %d %v", status, out)
	}
	// Pairing is refused while paused.
	code, _ = e.pairing.Current(time.Now())
	status, out = e.do("POST", "/v1/pair", fmt.Sprintf(`{"code":%q,"name":"Other"}`, code), nil)
	if status != http.StatusLocked {
		t.Fatalf("pair while paused: %d %v", status, out)
	}
	// Unpausing accepts commands again.
	e.srv.SetPaused(false)
	status, out = e.do("POST", "/v1/command", body, signedHeaders(e.devID, e.key, "POST", "/v1/command", body))
	if status != http.StatusOK {
		t.Fatalf("command after resume: %d %v", status, out)
	}
	<-e.power.done
}

func TestClipboard(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")

	body := `{"text":"hello from the phone"}`
	status, out := e.do("POST", "/v1/clipboard", body, signedHeaders(e.devID, e.key, "POST", "/v1/clipboard", body))
	if status != http.StatusOK || e.clip.get() != "hello from the phone" {
		t.Fatalf("clipboard failed: %d %v %q", status, out, e.clip.get())
	}

	// Unsigned clipboard is refused.
	status, _ = e.do("POST", "/v1/clipboard", `{"text":"evil"}`, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unsigned clipboard: %d", status)
	}

	// Empty text is refused.
	empty := `{"text":"   "}`
	status, out = e.do("POST", "/v1/clipboard", empty, signedHeaders(e.devID, e.key, "POST", "/v1/clipboard", empty))
	if status != http.StatusBadRequest || out["error"] != "empty_text" {
		t.Fatalf("empty text: %d %v", status, out)
	}

	// Too long text is refused.
	big := `{"text":"` + strings.Repeat("a", MaxClipboardText+1) + `"}`
	status, out = e.do("POST", "/v1/clipboard", big, signedHeaders(e.devID, e.key, "POST", "/v1/clipboard", big))
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("too long text: %d %v", status, out)
	}
}

func TestUnpairedDeviceIsRefused(t *testing.T) {
	e := newEnv(t)
	code, _ := e.pairing.Current(time.Now())
	e.pairPhone(code, "Pixel 8")
	e.st.RemoveDevice(e.devID)
	status, out := e.do("GET", "/v1/status", "", signedHeaders(e.devID, e.key, "GET", "/v1/status", ""))
	if status != http.StatusUnauthorized {
		t.Fatalf("unpaired device got status: %d %v", status, out)
	}
}

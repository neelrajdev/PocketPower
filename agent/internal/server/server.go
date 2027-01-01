// Package server is the small HTTP API of PocketPower.
//
// Power actions (sleep, shutdown, restart, lock, media keys, timers, find,
// custom buttons) are accepted from a paired phone and must carry a valid
// signature. Shutdown and restart wait in a short cancel window before they
// run. /v1/pair is protected by the one-time code from the tray app, and
// /v1/ping is protected by the local script key.
package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"pocketpower/agent/internal/auth"
	"pocketpower/agent/internal/store"
)

// Actions accepted from the phone.
const (
	ActionSleep    = "sleep"
	ActionShutdown = "shutdown"
	ActionRestart  = "restart"
	ActionCancel   = "cancel"

	ActionLock       = "lock"
	ActionLockMute   = "lock_mute"
	ActionMute       = "mute"
	ActionPlayPause  = "play_pause"
	ActionNext       = "next"
	ActionVolumeUp   = "volume_up"
	ActionVolumeDown = "volume_down"
	ActionFind       = "find"

	ActionSleepIn       = "sleep_in"
	ActionSleepInCancel = "sleep_in_cancel"
	ActionCustom        = "custom"
)

// Headers used for the request signature and the ping key.
const (
	HeaderDevice    = "X-PP-Device"
	HeaderTimestamp = "X-PP-Timestamp"
	HeaderNonce     = "X-PP-Nonce"
	HeaderSignature = "X-PP-Signature"

	// HeaderScriptKey carries the local script key for POST /v1/ping.
	HeaderScriptKey = "X-PP-Script-Key"
)

// MaxClipboardText is the longest clipboard text accepted, in bytes.
const MaxClipboardText = 8 * 1024

// MaxPingText is the longest ping text accepted, in bytes.
const MaxPingText = 200

// DefaultCancelWindow is how long shutdown and restart wait before running.
const DefaultCancelWindow = 10 * time.Second

// Power runs the real machine actions. The tray app passes the Windows version.
type Power interface {
	Sleep() error
	Shutdown() error
	Restart() error
	Lock() error
	Mute() error
	MediaKey(key string) error
	Beep() error
}

// Clipboard sets the laptop clipboard text.
type Clipboard interface {
	SetText(text string) error
}

// Stats is the laptop status shown on the phone. It is read only when the
// phone asks for /v1/status.
type Stats struct {
	BatteryPercent int   `json:"battery_percent"` // -1 when there is no battery
	Charging       bool  `json:"charging"`
	BatteryPresent bool  `json:"battery_present"`
	CPUPercent     int   `json:"cpu_percent"`
	DiskFreeMB     int64 `json:"disk_free_mb"`
	DiskTotalMB    int64 `json:"disk_total_mb"`
}

// StatsSource returns a fresh snapshot of the laptop status.
type StatsSource interface {
	Stats() Stats
}

// Info is the public description of the laptop.
type Info struct {
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Protocol  string   `json:"protocol"`
	Port      int      `json:"port"`
	Tailscale string   `json:"tailscale,omitempty"`
	IPs       []string `json:"ips,omitempty"`
}

// Config wires the server to its platform parts.
type Config struct {
	Power     Power
	Clipboard Clipboard
	// Stats is optional; without it the status has no laptop numbers.
	Stats StatsSource
	// Info describes the laptop.
	Info func() Info
	// Notify is called when pairing or the device list changes.
	Notify func()
	// Log records an action for the tray activity log.
	Log func(action, device string)
	// RunCommand runs one custom command from the tray, hidden.
	RunCommand func(command string) error
	// DownloadDir holds files the laptop shares with the phone.
	DownloadDir string
	// UploadDir receives files sent from the phone.
	UploadDir string
	// CancelWindow is how long shutdown and restart wait. Default 10 s.
	CancelWindow time.Duration
	// Delay between the HTTP reply and an immediate action, so the phone gets
	// its answer before the laptop sleeps. Default 500 ms.
	Delay time.Duration
}

type scheduled struct {
	action string
	device string
	timer  *time.Timer
	at     time.Time
}

type sleepTimer struct {
	minutes int
	device  string
	timer   *time.Timer
	at      time.Time
}

// Server holds the HTTP handlers.
type Server struct {
	cfg     Config
	store   *store.Store
	pairing *auth.Pairing
	nonces  *auth.NonceCache
	paused  atomic.Bool
	mux     *http.ServeMux

	mu         sync.Mutex
	pending    *scheduled
	timer      *sleepTimer
	pingSeq    int64
	pingText   string
	pingAt     time.Time
	pingDevice string
}

// New builds a server. pairing may be nil, then pairing is refused.
func New(cfg Config, st *store.Store, pairing *auth.Pairing) *Server {
	if cfg.Delay <= 0 {
		cfg.Delay = 500 * time.Millisecond
	}
	if cfg.CancelWindow <= 0 {
		cfg.CancelWindow = DefaultCancelWindow
	}
	s := &Server{
		cfg:     cfg,
		store:   st,
		pairing: pairing,
		nonces:  auth.NewNonceCache(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", s.handleInfo)
	mux.HandleFunc("POST /v1/pair", s.handlePair)
	mux.HandleFunc("GET /v1/status", s.handleStatus)
	mux.HandleFunc("POST /v1/command", s.handleCommand)
	mux.HandleFunc("POST /v1/clipboard", s.handleClipboard)
	mux.HandleFunc("POST /v1/ping", s.handlePing)
	mux.HandleFunc("GET /v1/files", s.handleFileList)
	mux.HandleFunc("GET /v1/file", s.handleFileDownload)
	mux.HandleFunc("POST /v1/file", s.handleFileUpload)
	s.mux = mux
	return s
}

// Handler returns the HTTP handler for the API.
func (s *Server) Handler() http.Handler { return s.mux }

// SetPaused switches the daemon between accepting and refusing commands.
func (s *Server) SetPaused(v bool) { s.paused.Store(v) }

// Paused reports whether commands are currently refused.
func (s *Server) Paused() bool { return s.paused.Load() }

func (s *Server) info() Info {
	if s.cfg.Info == nil {
		return Info{Name: "Windows PC", Version: "1.1.0", Protocol: auth.Protocol}
	}
	info := s.cfg.Info()
	if info.Protocol == "" {
		info.Protocol = auth.Protocol
	}
	return info
}

type reply struct {
	OK            bool   `json:"ok"`
	Error         string `json:"error,omitempty"`
	Message       string `json:"message,omitempty"`
	Action        string `json:"action,omitempty"`
	Minutes       int    `json:"minutes,omitempty"`
	CancelSeconds int    `json:"cancel_seconds,omitempty"`
	Cancelled     bool   `json:"cancelled,omitempty"`
}

type pendingReply struct {
	Action      string `json:"action"`
	SecondsLeft int    `json:"seconds_left"`
}

type timerReply struct {
	Minutes     int `json:"minutes"`
	SecondsLeft int `json:"seconds_left"`
}

type commandInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type pingInfo struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

type statusReply struct {
	OK         bool          `json:"ok"`
	Name       string        `json:"name"`
	Version    string        `json:"version"`
	Paused     bool          `json:"paused"`
	Pending    *pendingReply `json:"pending,omitempty"`
	SleepTimer *timerReply   `json:"sleep_timer,omitempty"`
	Stats      *Stats        `json:"stats,omitempty"`
	Commands   []commandInfo `json:"commands"`
	Ping       *pingInfo     `json:"ping,omitempty"`
}

type pairReply struct {
	OK        bool   `json:"ok"`
	DeviceID  string `json:"device_id"`
	DeviceKey string `json:"device_key"`
	Laptop    string `json:"laptop"`
}

type pingReply struct {
	OK bool  `json:"ok"`
	ID int64 `json:"id"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, reply{Error: code, Message: message})
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "too_large", "The request is too large")
		return nil, false
	}
	return body, true
}

// authorize checks the phone signature and returns nil when the request is
// allowed.
func (s *Server) authorize(r *http.Request, body []byte) error {
	deviceID := r.Header.Get(HeaderDevice)
	key, ok := s.store.Key(deviceID)
	if !ok {
		return auth.ErrBadSignature
	}
	err := auth.Verify(key, deviceID, r.Header.Get(HeaderTimestamp), r.Header.Get(HeaderNonce),
		r.Method, r.URL.Path, body, r.Header.Get(HeaderSignature), time.Now(), s.nonces)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrStaleTime):
		return err
	case errors.Is(err, auth.ErrReplay):
		return err
	default:
		return auth.ErrBadSignature
	}
}

func (s *Server) denyAuth(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrStaleTime):
		fail(w, http.StatusUnauthorized, "clock", "The phone clock and the laptop clock differ too much")
	case errors.Is(err, auth.ErrReplay):
		fail(w, http.StatusUnauthorized, "replay", "This request was already used")
	default:
		fail(w, http.StatusUnauthorized, "unauthorized", "This phone is not paired with the laptop")
	}
}

func (s *Server) logAction(action, device string) {
	if s.cfg.Log != nil {
		s.cfg.Log(action, device)
	}
}

func (s *Server) afterDelay(fn func()) {
	time.AfterFunc(s.cfg.Delay, fn)
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.info())
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if err := s.authorize(r, nil); err != nil {
		s.denyAuth(w, err)
		return
	}
	info := s.info()
	out := statusReply{OK: true, Name: info.Name, Version: info.Version, Paused: s.paused.Load()}
	now := time.Now()

	s.mu.Lock()
	if s.pending != nil {
		out.Pending = &pendingReply{Action: s.pending.action, SecondsLeft: secondsLeft(s.pending.at, now)}
	}
	if s.timer != nil {
		out.SleepTimer = &timerReply{Minutes: s.timer.minutes, SecondsLeft: secondsLeft(s.timer.at, now)}
	}
	if s.pingSeq > 0 {
		out.Ping = &pingInfo{ID: s.pingSeq, Text: s.pingText, At: s.pingAt.Unix()}
	}
	s.mu.Unlock()

	if s.cfg.Stats != nil {
		st := s.cfg.Stats.Stats()
		out.Stats = &st
	}
	cmds := s.store.Commands()
	out.Commands = make([]commandInfo, 0, len(cmds))
	for _, c := range cmds {
		out.Commands = append(out.Commands, commandInfo{ID: c.ID, Name: c.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

func secondsLeft(at, now time.Time) int {
	left := at.Sub(now).Seconds()
	if left < 0 {
		return 0
	}
	return int(math.Ceil(left))
}

func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	if s.pairing == nil {
		fail(w, http.StatusForbidden, "pairing_closed", "Pairing is turned off")
		return
	}
	body, ok := readBody(w, r, 1024)
	if !ok {
		return
	}
	if s.paused.Load() {
		fail(w, http.StatusLocked, "paused", "The laptop is paused")
		return
	}
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "The request is not valid")
		return
	}
	if !s.pairing.Redeem(req.Code, time.Now()) {
		if s.cfg.Notify != nil {
			s.cfg.Notify()
		}
		fail(w, http.StatusUnauthorized, "bad_code", "The pairing code is wrong or expired")
		return
	}
	dev, err := s.store.AddDevice(req.Name)
	if err != nil {
		if s.cfg.Notify != nil {
			s.cfg.Notify()
		}
		if errors.Is(err, store.ErrFull) {
			fail(w, http.StatusConflict, "full", "Too many phones are paired. Unpair one in the laptop tray app first")
			return
		}
		fail(w, http.StatusInternalServerError, "store_failed", "The laptop could not save the pairing")
		return
	}
	if s.cfg.Notify != nil {
		s.cfg.Notify()
	}
	writeJSON(w, http.StatusOK, pairReply{OK: true, DeviceID: dev.ID, DeviceKey: dev.Key, Laptop: s.info().Name})
}

// schedulePending plans a shutdown or restart after the cancel window. A new
// request replaces an older one.
func (s *Server) schedulePending(action, device string, run func() error) int {
	window := s.cfg.CancelWindow
	s.mu.Lock()
	if s.pending != nil && s.pending.timer != nil {
		s.pending.timer.Stop()
	}
	p := &scheduled{action: action, device: device, at: time.Now().Add(window)}
	p.timer = time.AfterFunc(window, func() {
		s.mu.Lock()
		if s.pending == p {
			s.pending = nil
		}
		s.mu.Unlock()
		if err := run(); err == nil {
			s.logAction(action+" (done)", device)
		}
	})
	s.pending = p
	s.mu.Unlock()
	return int(math.Ceil(window.Seconds()))
}

// cancelPending stops a waiting shutdown or restart. It reports whether one
// was waiting.
func (s *Server) cancelPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return false
	}
	if s.pending.timer != nil {
		s.pending.timer.Stop()
	}
	s.pending = nil
	return true
}

func (s *Server) setSleepTimer(minutes int, device string) {
	s.setSleepTimerAt(time.Now().Add(time.Duration(minutes)*time.Minute), minutes, device)
}

// setSleepTimerAt schedules sleep at a fixed time. Tests use it with a short
// wait; the phone path always goes through setSleepTimer.
func (s *Server) setSleepTimerAt(at time.Time, minutes int, device string) {
	s.mu.Lock()
	if s.timer != nil && s.timer.timer != nil {
		s.timer.timer.Stop()
	}
	d := time.Until(at)
	if d < 0 {
		d = 0
	}
	t := &sleepTimer{minutes: minutes, device: device, at: at}
	t.timer = time.AfterFunc(d, func() {
		s.mu.Lock()
		if s.timer == t {
			s.timer = nil
		}
		s.mu.Unlock()
		if err := s.cfg.Power.Sleep(); err == nil {
			s.logAction("sleep timer (done)", device)
		}
	})
	s.timer = t
	s.mu.Unlock()
}

func (s *Server) cancelSleepTimer() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil {
		return false
	}
	if s.timer.timer != nil {
		s.timer.timer.Stop()
	}
	s.timer = nil
	return true
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, 2048)
	if !ok {
		return
	}
	if err := s.authorize(r, body); err != nil {
		s.denyAuth(w, err)
		return
	}
	var req struct {
		Action  string `json:"action"`
		Minutes int    `json:"minutes"`
		ID      string `json:"id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "The request is not valid")
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	device := s.store.DeviceName(r.Header.Get(HeaderDevice))

	// Cancel works while paused too: a mis-tap must always be stoppable.
	if action == ActionCancel {
		cancelled := s.cancelPending()
		if cancelled {
			s.logAction("cancel shutdown/restart", device)
		} else {
			s.logAction("cancel (nothing pending)", device)
		}
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action, Cancelled: cancelled})
		return
	}
	if s.paused.Load() {
		fail(w, http.StatusLocked, "paused", "The laptop is paused")
		return
	}

	power := s.cfg.Power
	switch action {
	case ActionSleep:
		s.afterDelay(func() { _ = power.Sleep() })
		s.logAction(ActionSleep, device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action})
	case ActionShutdown, ActionRestart:
		run := power.Shutdown
		if action == ActionRestart {
			run = power.Restart
		}
		secs := s.schedulePending(action, device, run)
		s.logAction(fmt.Sprintf("%s requested (%d s to cancel)", action, secs), device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action, CancelSeconds: secs})
	case ActionLock:
		s.afterDelay(func() { _ = power.Lock() })
		s.logAction("lock screen", device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action})
	case ActionLockMute:
		s.afterDelay(func() {
			if err := power.Lock(); err == nil {
				_ = power.Mute()
			}
		})
		s.logAction("lock and mute", device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action})
	case ActionMute:
		s.afterDelay(func() { _ = power.Mute() })
		s.logAction("mute", device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action})
	case ActionPlayPause, ActionNext, ActionVolumeUp, ActionVolumeDown:
		key := action
		s.afterDelay(func() { _ = power.MediaKey(key) })
		s.logAction("media: "+key, device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action})
	case ActionFind:
		go func() { _ = power.Beep() }()
		s.logAction("find laptop (beep)", device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action})
	case ActionSleepIn:
		if req.Minutes != 15 && req.Minutes != 30 && req.Minutes != 60 {
			fail(w, http.StatusBadRequest, "bad_minutes", "The sleep timer must be 15, 30 or 60 minutes")
			return
		}
		s.setSleepTimer(req.Minutes, device)
		s.logAction(fmt.Sprintf("sleep timer set to %d min", req.Minutes), device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action, Minutes: req.Minutes})
	case ActionSleepInCancel:
		cancelled := s.cancelSleepTimer()
		s.logAction("cancel sleep timer", device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action, Cancelled: cancelled})
	case ActionCustom:
		if s.cfg.RunCommand == nil {
			fail(w, http.StatusInternalServerError, "command_failed", "The laptop cannot run custom commands")
			return
		}
		cmd, found := s.store.Command(req.ID)
		if !found {
			fail(w, http.StatusNotFound, "unknown_command", "That custom button no longer exists")
			return
		}
		run := s.cfg.RunCommand
		s.afterDelay(func() { _ = run(cmd.Command) })
		s.logAction("custom: "+cmd.Name, device)
		writeJSON(w, http.StatusOK, reply{OK: true, Action: action})
	default:
		fail(w, http.StatusBadRequest, "bad_action", "Only the PocketPower actions are allowed")
	}
}

func cleanPingText(text string) string {
	text = strings.TrimSpace(text)
	var b strings.Builder
	for _, r := range text {
		if r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	for len(out) > MaxPingText {
		_, size := utf8.DecodeLastRuneInString(out)
		out = out[:len(out)-size]
	}
	if out == "" {
		out = "Done"
	}
	return out
}

// handlePing is the small endpoint local scripts call. It needs the local
// script key, not a phone signature.
func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	if !s.store.CheckScriptKey(r.Header.Get(HeaderScriptKey)) {
		fail(w, http.StatusUnauthorized, "unauthorized", "Wrong or missing ping key")
		return
	}
	body, ok := readBody(w, r, 4096)
	if !ok {
		return
	}
	var text string
	var j struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &j); err == nil && strings.TrimSpace(j.Text) != "" {
		text = j.Text
	} else {
		text = string(body)
	}
	text = cleanPingText(text)
	s.mu.Lock()
	s.pingSeq++
	s.pingText = text
	s.pingAt = time.Now()
	s.pingDevice = "script"
	id := s.pingSeq
	s.mu.Unlock()
	s.logAction("ping: "+text, "script")
	writeJSON(w, http.StatusOK, pingReply{OK: true, ID: id})
}

func (s *Server) handleClipboard(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, 32*1024)
	if !ok {
		return
	}
	if err := s.authorize(r, body); err != nil {
		s.denyAuth(w, err)
		return
	}
	if s.paused.Load() {
		fail(w, http.StatusLocked, "paused", "The laptop is paused")
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "The request is not valid")
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		fail(w, http.StatusBadRequest, "empty_text", "There is no text to send")
		return
	}
	if len(req.Text) > MaxClipboardText {
		fail(w, http.StatusRequestEntityTooLarge, "too_long", "The text is too long")
		return
	}
	if s.cfg.Clipboard == nil {
		fail(w, http.StatusInternalServerError, "clipboard_failed", "The laptop could not copy the text")
		return
	}
	if err := s.cfg.Clipboard.SetText(req.Text); err != nil {
		fail(w, http.StatusInternalServerError, "clipboard_failed", "The laptop could not copy the text")
		return
	}
	s.logAction("clipboard from phone", s.store.DeviceName(r.Header.Get(HeaderDevice)))
	writeJSON(w, http.StatusOK, reply{OK: true})
}

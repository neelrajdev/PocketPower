// Package server is the small HTTP API of PocketPower.
//
// Only three power actions exist: sleep, shutdown and restart. Every request
// except /v1/info and /v1/pair must carry a valid signature from a paired
// phone. /v1/pair is protected by the one-time code from the tray app.
package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"pocketpower/agent/internal/auth"
	"pocketpower/agent/internal/store"
)

// Power actions accepted from the phone.
const (
	ActionSleep    = "sleep"
	ActionShutdown = "shutdown"
	ActionRestart  = "restart"
)

// Headers used for the request signature.
const (
	HeaderDevice    = "X-PP-Device"
	HeaderTimestamp = "X-PP-Timestamp"
	HeaderNonce     = "X-PP-Nonce"
	HeaderSignature = "X-PP-Signature"
)

// MaxClipboardText is the longest clipboard text accepted, in bytes.
const MaxClipboardText = 8 * 1024

// Power runs the real machine actions. The tray app passes the Windows version.
type Power interface {
	Sleep() error
	Shutdown() error
	Restart() error
}

// Clipboard sets the laptop clipboard text.
type Clipboard interface {
	SetText(text string) error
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
	Info      func() Info
	// Notify is called when pairing or the device list changes.
	Notify func()
	// Delay between the HTTP reply and the power action, so the phone gets
	// its answer before the laptop sleeps. Default 500 ms.
	Delay time.Duration
}

// Server holds the HTTP handlers.
type Server struct {
	cfg     Config
	store   *store.Store
	pairing *auth.Pairing
	nonces  *auth.NonceCache
	paused  atomic.Bool
	mux     *http.ServeMux
}

// New builds a server. pairing may be nil, then pairing is refused.
func New(cfg Config, st *store.Store, pairing *auth.Pairing) *Server {
	if cfg.Delay <= 0 {
		cfg.Delay = 500 * time.Millisecond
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
		return Info{Name: "Windows PC", Version: "1.0.0", Protocol: auth.Protocol}
	}
	info := s.cfg.Info()
	if info.Protocol == "" {
		info.Protocol = auth.Protocol
	}
	return info
}

type reply struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
	Action  string `json:"action,omitempty"`
}

type statusReply struct {
	OK      bool   `json:"ok"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Paused  bool   `json:"paused"`
}

type pairReply struct {
	OK        bool   `json:"ok"`
	DeviceID  string `json:"device_id"`
	DeviceKey string `json:"device_key"`
	Laptop    string `json:"laptop"`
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

// authError maps auth failures to one plain HTTP answer.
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

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.info())
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if err := s.authorize(r, nil); err != nil {
		s.denyAuth(w, err)
		return
	}
	info := s.info()
	writeJSON(w, http.StatusOK, statusReply{OK: true, Name: info.Name, Version: info.Version, Paused: s.paused.Load()})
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

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, 1024)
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
		Action string `json:"action"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "The request is not valid")
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	var run func() error
	switch action {
	case ActionSleep:
		run = s.cfg.Power.Sleep
	case ActionShutdown:
		run = s.cfg.Power.Shutdown
	case ActionRestart:
		run = s.cfg.Power.Restart
	default:
		fail(w, http.StatusBadRequest, "bad_action", "Only sleep, restart and shut down are allowed")
		return
	}
	writeJSON(w, http.StatusOK, reply{OK: true, Action: action})
	// Give the reply time to reach the phone, then run the action.
	time.AfterFunc(s.cfg.Delay, func() { _ = run() })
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
	writeJSON(w, http.StatusOK, reply{OK: true})
}

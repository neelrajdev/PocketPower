package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pocketpower/agent/internal/auth"
	"pocketpower/agent/internal/discovery"
	"pocketpower/agent/internal/server"
	"pocketpower/agent/internal/store"
)

const (
	// Version is the agent version, shown in the tray and on the phone.
	Version = "1.1.0"

	// HTTPPort is the TCP port of the small HTTP API.
	HTTPPort = 47824

	// UDPPort is the port of the discovery beacon.
	UDPPort = discovery.UDPPort

	// BeaconEvery is how often the laptop announces itself.
	BeaconEvery = 3 * time.Second
)

// App holds all state of the running daemon. It is shared by the tray UI and
// the HTTP server.
type App struct {
	Store     *store.Store
	Pairing   *auth.Pairing
	Server    *server.Server
	Power     server.Power
	Clipboard server.Clipboard
	Name      string
	Logf      func(format string, args ...any)

	// DownloadDir holds files the laptop shares with the phone.
	DownloadDir string
	// UploadDir receives files sent from the phone.
	UploadDir string
	// Activity keeps the last 50 actions for the tray log.
	Activity *ActivityLog

	// Changes receives a value when the tray should refresh (new pairing code,
	// a phone paired or unpaired, paused or resumed, a new action).
	Changes chan struct{}

	lastCode string
	mu       sync.Mutex
}

// NewApp loads the state file and builds the daemon parts. It does not start
// any network activity yet; call Start for that.
func NewApp() (*App, error) {
	st, err := store.Load(store.DefaultDir())
	if err != nil {
		return nil, err
	}
	power, clip, sys := newPlatformParts()
	name := hostName()
	dropDir, uploadDir := defaultDirs()
	a := &App{
		Store:       st,
		Pairing:     auth.NewPairing(time.Now(), auth.PairCodeTTL),
		Power:       power,
		Clipboard:   clip,
		Name:        name,
		Logf:        func(string, ...any) {},
		DownloadDir: dropDir,
		UploadDir:   uploadDir,
		Activity:    &ActivityLog{},
		Changes:     make(chan struct{}, 1),
	}
	a.Server = server.New(server.Config{
		Power:        power,
		Clipboard:    clip,
		Stats:        sys,
		Info:         a.Info,
		Notify:       a.notify,
		Log:          a.logAction,
		RunCommand:   newCommandRunner(),
		DownloadDir:  dropDir,
		UploadDir:    uploadDir,
		CancelWindow: 10 * time.Second,
	}, st, a.Pairing)
	code, _ := a.Pairing.Current(time.Now())
	a.lastCode = code
	return a, nil
}

// defaultDirs returns the two folders used for file sharing. By default both
// are the user's Downloads\PocketPower folder. The state folder is the
// fallback when there is no home folder.
func defaultDirs() (shared, received string) {
	stateDir := store.DefaultDir()
	shared = filepath.Join(stateDir, "drop")
	received = filepath.Join(stateDir, "files")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dl := filepath.Join(home, "Downloads", "PocketPower")
		if dl != "" {
			shared = dl
			received = dl
		}
	}
	_ = os.MkdirAll(shared, 0o700)
	return shared, received
}

// logAction adds a line to the tray activity log and refreshes the tray.
func (a *App) logAction(action, device string) {
	a.Activity.Add(time.Now(), action, device)
	a.notify()
}

func hostName() string {
	name, err := os.Hostname()
	name = cleanHost(name)
	if err != nil || name == "" {
		return "Windows PC"
	}
	return name
}

func cleanHost(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if r > 0x20 && r != 0x7f {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}

// Info describes this laptop for the phone.
func (a *App) Info() server.Info {
	return server.Info{
		Name:      a.Name,
		Version:   Version,
		Protocol:  auth.Protocol,
		Port:      HTTPPort,
		Tailscale: discovery.TailscaleIP(),
		IPs:       discovery.LocalIPv4s(),
	}
}

func (a *App) beacon() discovery.Beacon {
	info := a.Info()
	return discovery.Beacon{
		Protocol:  discovery.ProtocolVersion,
		Name:      info.Name,
		Port:      info.Port,
		IPs:       info.IPs,
		Tailscale: info.Tailscale,
		Version:   info.Version,
	}
}

// notify wakes up the UI. It never blocks.
func (a *App) notify() {
	select {
	case a.Changes <- struct{}{}:
	default:
	}
}

// Start opens the HTTP listener and the UDP beacon. Both stop when ctx ends.
func (a *App) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp4", fmt.Sprintf(":%d", HTTPPort))
	if err != nil {
		return fmt.Errorf("cannot listen on TCP port %d: %w", HTTPPort, err)
	}
	if err := discovery.ListenAndAnnounce(ctx, UDPPort, BeaconEvery, a.beacon, a.Logf); err != nil {
		_ = ln.Close()
		return fmt.Errorf("cannot open UDP port %d: %w", UDPPort, err)
	}
	httpSrv := &http.Server{
		Handler:           a.Server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.Logf("http server stopped: %v", err)
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()
	go a.watchPairCode(ctx)
	return nil
}

// watchPairCode rotates the one-time code and tells the UI when it changed.
func (a *App) watchPairCode(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			code, _ := a.Pairing.Current(now)
			a.mu.Lock()
			changed := code != a.lastCode
			a.lastCode = code
			a.mu.Unlock()
			if changed {
				a.notify()
			}
		}
	}
}

// SetPaused switches between Running and Paused.
func (a *App) SetPaused(v bool) {
	a.Server.SetPaused(v)
	a.notify()
}

// NewCode replaces the pairing code right away.
func (a *App) NewCode() string {
	code := a.Pairing.Refresh(time.Now())
	a.mu.Lock()
	a.lastCode = code
	a.mu.Unlock()
	a.notify()
	return code
}

// Code returns the active code and the time left before it expires.
func (a *App) Code(now time.Time) (string, time.Duration) {
	code, expires := a.Pairing.Current(now)
	left := time.Until(expires)
	if left < 0 {
		left = 0
	}
	return code, left
}

// Devices returns the paired phones.
func (a *App) Devices() []store.Device {
	return a.Store.List()
}

// Unpair removes a paired phone.
func (a *App) Unpair(id string) bool {
	ok := a.Store.RemoveDevice(id)
	a.notify()
	return ok
}

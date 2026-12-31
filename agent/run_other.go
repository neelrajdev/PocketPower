//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pocketpower/agent/internal/discovery"
	"pocketpower/agent/internal/server"
)

// This build is for development on Linux or macOS only. It has no tray icon
// and does not sleep, shut down or restart anything. Windows is the target.

func main() { run() }

func run() {
	app, err := NewApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pocketpower:", err)
		os.Exit(1)
	}
	app.Logf = func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, "pocketpower: "+format+"\n", args...)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Start(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "pocketpower:", err)
		os.Exit(1)
	}
	code, left := app.Code(time.Now())
	fmt.Printf("PocketPower %s (dev build, no tray) is running as %q\n", Version, app.Name)
	fmt.Printf("HTTP port %d, UDP port %d. Tailscale IP: %q\n", HTTPPort, UDPPort, discovery.TailscaleIP())
	fmt.Printf("Pairing code: %s (valid %s)\n", code, humanLeft(left))
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-app.Changes:
				c, _ := app.Code(time.Now())
				fmt.Printf("Pairing code: %s. Paired phones: %d. Paused: %v\n", c, len(app.Devices()), app.Server.Paused())
			}
		}
	}()
	<-ctx.Done()
	fmt.Println("stopped")
}

// Platform stubs for non-Windows development builds.

func newPlatformParts() (server.Power, server.Clipboard) {
	return devPower{}, devClipboard{}
}

type devPower struct{}

func (devPower) Sleep() error    { return errors.New("sleep is only implemented on Windows") }
func (devPower) Shutdown() error { return errors.New("shut down is only implemented on Windows") }
func (devPower) Restart() error  { return errors.New("restart is only implemented on Windows") }

type devClipboard struct{}

func (devClipboard) SetText(string) error { return nil }

func autostartEnabled() bool         { return false }
func setAutostart(enable bool) error { return nil }

func humanLeft(d time.Duration) string {
	if d >= time.Minute {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	s := int(d / time.Second)
	if s < 1 {
		s = 1
	}
	return fmt.Sprintf("%d s", s)
}

//go:build windows

package main

import (
	"context"
	"fmt"
	"runtime/debug"
	"time"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
)

func main() { run() }

func run() {
	// Keep the heap small: the goal is a few MB of RAM while idle.
	debug.SetMemoryLimit(6 << 20)
	debug.SetGCPercent(50)

	// Only one copy of the tray app. The named mutex ends with the process.
	mutexName, _ := windows.UTF16PtrFromString(`Local\PocketPowerAgent`)
	if _, err := windows.CreateMutex(nil, false, mutexName); err == windows.ERROR_ALREADY_EXISTS {
		return
	}

	app, err := NewApp()
	if err != nil {
		messageBox("PocketPower", "PocketPower cannot read its state file.\n\n"+err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := app.Start(ctx); err != nil {
		messageBox("PocketPower cannot start", err.Error()+
			"\n\nAnother program may be using TCP port 47824 or UDP port 47823.")
		return
	}

	ui := &trayUI{app: app, cancel: cancel, refresh: make(chan struct{}, 1)}
	systray.Run(ui.onReady, func() { cancel() })
}

type trayUI struct {
	app     *App
	cancel  context.CancelFunc
	refresh chan struct{}
}

func (u *trayUI) onReady() {
	u.rebuild()
	go func() {
		for {
			select {
			case <-u.app.Changes:
				u.rebuild()
			case <-u.refresh:
				u.rebuild()
			}
		}
	}()
}

func (u *trayUI) requestRefresh() {
	select {
	case u.refresh <- struct{}{}:
	default:
	}
}

// onClick runs fn for every click on item until the item is removed.
func (u *trayUI) onClick(item *systray.MenuItem, fn func()) {
	go func() {
		for range item.ClickedCh {
			go fn()
		}
	}()
}

// rebuild redraws the whole tray menu from the current state.
func (u *trayUI) rebuild() {
	paused := u.app.Server.Paused()
	status := "Running"
	toggle := "pause"
	icon := runningIcon
	if paused {
		status = "Paused"
		toggle = "resume"
		icon = pausedIcon
	}
	systray.SetIcon(icon)
	systray.SetTitle("PocketPower")
	systray.SetTooltip("PocketPower: " + status)

	systray.ResetMenu()

	statusItem := systray.AddMenuItem("Status: "+status+"   (click to "+toggle+")", "PocketPower is "+status)
	u.onClick(statusItem, func() {
		u.app.SetPaused(!u.app.Server.Paused())
	})

	code, left := u.app.Code(time.Now())
	codeItem := systray.AddMenuItem(fmt.Sprintf("Pairing code: %s   (valid %s)", code, humanLeft(left)),
		"Type this code in the PocketPower app. Click for a new code.")
	u.onClick(codeItem, func() {
		u.app.NewCode()
	})

	systray.AddSeparator()

	devices := u.app.Devices()
	if len(devices) == 0 {
		empty := systray.AddMenuItem("No phones paired yet", "Enter the pairing code in the phone app")
		empty.Disable()
	} else {
		parent := systray.AddMenuItem(fmt.Sprintf("Paired phones: %d", len(devices)), "Open to unpair a phone")
		for _, d := range devices {
			id := d.ID
			child := parent.AddSubMenuItem("Unpair  "+d.Name, "Remove this phone")
			u.onClick(child, func() {
				u.app.Unpair(id)
			})
		}
	}

	systray.AddSeparator()

	auto := systray.AddMenuItemCheckbox("Start with Windows", "Run PocketPower when you sign in", autostartEnabled())
	u.onClick(auto, func() {
		want := !auto.Checked()
		if err := setAutostart(want); err != nil {
			messageBox("PocketPower", "Cannot change the start-up setting.\n\n"+err.Error())
			return
		}
		if want {
			auto.Check()
		} else {
			auto.Uncheck()
		}
		u.requestRefresh()
	})

	systray.AddSeparator()

	quit := systray.AddMenuItem("Quit PocketPower", "Stop PocketPower. Phones can no longer reach this laptop.")
	u.onClick(quit, func() {
		u.cancel()
		systray.Quit()
	})
}

func humanLeft(d time.Duration) string {
	if d >= time.Minute {
		m := int(d / time.Minute)
		if m == 1 {
			return "1 min"
		}
		return fmt.Sprintf("%d min", m)
	}
	s := int(d / time.Second)
	if s < 1 {
		s = 1
	}
	return fmt.Sprintf("%d s", s)
}

func messageBox(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")
	_, _, _ = proc.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10) // MB_ICONERROR
}

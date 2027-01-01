//go:build windows

package main

import (
	"context"
	"fmt"
	"os/exec"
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

	u.addCustomMenu()
	u.addFilesMenu()

	ping := systray.AddMenuItem("Copy ping key for scripts", "Copy the key that curl needs for POST /v1/ping")
	u.onClick(ping, func() {
		if err := u.app.Clipboard.SetText(u.app.Store.ScriptKey()); err != nil {
			messageBox("PocketPower", "Cannot copy the ping key.\n\n"+err.Error())
			return
		}
		messageBoxInfo("PocketPower", "Ping key copied to the clipboard.\n\nUse it with:\ncurl -X POST http://127.0.0.1:47824/v1/ping -H \"X-PP-Script-Key: KEY\" -d \"Build finished\"")
	})

	u.addActivityMenu()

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

// addCustomMenu shows the custom buttons and the commands.json editor.
func (u *trayUI) addCustomMenu() {
	cmds := u.app.Store.Commands()
	parent := systray.AddMenuItem(fmt.Sprintf("Custom commands: %d", len(cmds)),
		"Buttons shown on the phone. Commands run hidden on this laptop.")
	edit := parent.AddSubMenuItem("Add or edit commands… (opens Notepad)",
		"Edit commands.json, then save and close Notepad")
	u.onClick(edit, func() {
		if err := u.app.EditCommands(); err != nil {
			messageBox("PocketPower", "Cannot open the commands file.\n\n"+err.Error())
			return
		}
		u.app.notify()
	})
	reload := parent.AddSubMenuItem("Reload commands file", "Read commands.json again")
	u.onClick(reload, func() {
		if err := u.app.Store.ReloadCommands(); err != nil {
			messageBox("PocketPower", "Cannot read the commands file.\n\n"+err.Error())
			return
		}
		u.app.notify()
	})
	for _, c := range cmds {
		id := c.ID
		remove := parent.AddSubMenuItem("Remove  "+c.Name, c.Command)
		u.onClick(remove, func() {
			u.app.Store.RemoveCommand(id)
			u.app.notify()
		})
	}
}

// addFilesMenu opens the two file folders used for file sharing.
func (u *trayUI) addFilesMenu() {
	parent := systray.AddMenuItem("Files", "File sharing folders")
	shared := parent.AddSubMenuItem("Open shared folder (files for phone)",
		"Put files here to see them on the phone: "+u.app.DownloadDir)
	u.onClick(shared, func() {
		_ = openFolder(u.app.DownloadDir)
	})
	received := parent.AddSubMenuItem("Open folder of phone files",
		"Files sent from the phone are saved here: "+u.app.UploadDir)
	u.onClick(received, func() {
		_ = openFolder(u.app.UploadDir)
	})
}

// addActivityMenu shows the last entries of the activity log.
func (u *trayUI) addActivityMenu() {
	entries := u.app.Activity.Entries()
	parent := systray.AddMenuItem(fmt.Sprintf("Activity log: %d", len(entries)),
		"The last 50 actions sent from paired phones")
	if len(entries) == 0 {
		empty := parent.AddSubMenuItem("No activity yet", "")
		empty.Disable()
		return
	}
	limit := len(entries)
	if limit > 12 {
		limit = 12
	}
	for i := 0; i < limit; i++ {
		item := parent.AddSubMenuItem(entries[i].Line(), "")
		item.Disable()
	}
}

// EditCommands opens commands.json in Notepad and reloads it when the editor
// closes.
func (a *App) EditCommands() error {
	path := a.Store.CommandsPath()
	if err := a.Store.ReloadCommands(); err != nil {
		return err
	}
	cmd := exec.Command("notepad.exe", path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
		if err := a.Store.ReloadCommands(); err == nil {
			a.notify()
		}
	}()
	return nil
}

// openFolder opens a folder in Explorer.
func openFolder(path string) error {
	cmd := exec.Command("explorer.exe", path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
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
	messageBoxFlags(title, text, 0x10) // MB_ICONERROR
}

func messageBoxInfo(title, text string) {
	messageBoxFlags(title, text, 0x40) // MB_ICONINFORMATION
}

func messageBoxFlags(title, text string, flags uintptr) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")
	_, _, _ = proc.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
}

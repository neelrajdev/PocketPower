//go:build windows

package main

import (
	"errors"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"pocketpower/agent/internal/server"
)

// newPlatformParts returns the real Windows power, clipboard and status parts.
func newPlatformParts() (server.Power, server.Clipboard, server.StatsSource) {
	return winPower{}, winClipboard{}, &winStats{}
}

// newCommandRunner runs a custom command hidden through cmd.exe.
func newCommandRunner() func(string) error {
	return func(command string) error {
		return runHidden("cmd.exe", "/c", command)
	}
}

type winPower struct{}

// Sleep suspends the machine. SetSuspendState(hibernate=FALSE, force=TRUE,
// disableWakeEvents=FALSE) is a real suspend-to-RAM, not hibernate.
func (winPower) Sleep() error {
	if err := enableShutdownPrivilege(); err != nil {
		return err
	}
	proc := windows.NewLazySystemDLL("powrprof.dll").NewProc("SetSuspendState")
	r1, _, callErr := proc.Call(0, 1, 0)
	if r1 == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return callErr
		}
		return errors.New("SetSuspendState failed")
	}
	return nil
}

// Shutdown powers the machine off with the built-in shutdown.exe.
func (winPower) Shutdown() error {
	return runHidden("shutdown.exe", "/s", "/t", "0")
}

// Restart reboots the machine with the built-in shutdown.exe.
func (winPower) Restart() error {
	return runHidden("shutdown.exe", "/r", "/t", "0")
}

// Lock locks the Windows desktop, like Win+L.
func (winPower) Lock() error {
	r, _, callErr := procLockWorkStation.Call()
	if r == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return callErr
		}
		return errors.New("LockWorkStation failed")
	}
	return nil
}

// Mute toggles the system mute, the same as the keyboard mute key.
func (winPower) Mute() error {
	pressKey(vkVolumeMute)
	return nil
}

// MediaKey sends one media key to Windows.
func (winPower) MediaKey(key string) error {
	switch key {
	case server.ActionPlayPause:
		pressKey(vkMediaPlayPause)
	case server.ActionNext:
		pressKey(vkMediaNextTrack)
	case server.ActionVolumeUp:
		pressKey(vkVolumeUp)
	case server.ActionVolumeDown:
		pressKey(vkVolumeDown)
	case server.ActionMute:
		pressKey(vkVolumeMute)
	default:
		return errors.New("unknown media key")
	}
	return nil
}

// Beep makes the laptop beep loudly for about four seconds. It uses the
// Windows low-level Beep call, which does not use the app volume.
func (winPower) Beep() error {
	for i := 0; i < 5; i++ {
		r, _, _ := procBeep.Call(1200, 400)
		if r == 0 {
			return errors.New("Beep failed")
		}
	}
	return nil
}

// Virtual key codes used by the media keys.
const (
	vkVolumeMute     = 0xAD
	vkVolumeDown     = 0xAE
	vkVolumeUp       = 0xAF
	vkMediaNextTrack = 0xB0
	vkMediaPlayPause = 0xB3
)

// pressKey sends a key press and release without moving the focus.
func pressKey(vk uintptr) {
	procKeybdEvent.Call(vk, 0, 0, 0)
	procKeybdEvent.Call(vk, 0, 0x0002, 0) // KEYEVENTF_KEYUP
}

// runHidden starts a console program without a console window.
func runHidden(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// enableShutdownPrivilege turns on SeShutdownPrivilege for this process.
// SetSuspendState needs it; a normal signed-in user has the right.
func enableShutdownPrivilege() error {
	var token windows.Token
	err := windows.OpenProcessToken(windows.CurrentProcess(),
		windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token)
	if err != nil {
		return err
	}
	defer token.Close()
	name, err := windows.UTF16PtrFromString("SeShutdownPrivilege")
	if err != nil {
		return err
	}
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, name, &luid); err != nil {
		return err
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0].Luid = luid
	tp.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if err := windows.AdjustTokenPrivileges(token, false, &tp, 0, nil, nil); err != nil {
		return err
	}
	if err := windows.GetLastError(); err != nil && err != windows.ERROR_SUCCESS {
		return err
	}
	return nil
}

// winClipboard sets the Windows clipboard text with plain Win32 calls.
type winClipboard struct{}

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procLockWorkStation  = user32.NewProc("LockWorkStation")
	procKeybdEvent       = user32.NewProc("keybd_event")
	procBeep             = kernel32.NewProc("Beep")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

func (winClipboard) SetText(text string) error {
	utf16, err := windows.UTF16FromString(text) // includes the ending NUL
	if err != nil {
		return err
	}
	size := uintptr(len(utf16) * 2)

	// Another app can hold the clipboard for a moment; retry a few times.
	opened := false
	for i := 0; i < 10; i++ {
		r, _, _ := procOpenClipboard.Call(0)
		if r != 0 {
			opened = true
			break
		}
		sleepMs(30)
	}
	if !opened {
		return errors.New("clipboard is busy")
	}
	defer procCloseClipboard.Call()

	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return errors.New("cannot clear the clipboard")
	}
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return errors.New("out of memory")
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		return errors.New("cannot lock memory")
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(utf16))
	copy(dst, utf16)
	procGlobalUnlock.Call(h)
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		return errors.New("cannot set the clipboard")
	}
	return nil
}

func sleepMs(ms int) {
	timeSleep(ms)
}

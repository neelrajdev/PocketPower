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

// newPlatformParts returns the real Windows power and clipboard parts.
func newPlatformParts() (server.Power, server.Clipboard) {
	return winPower{}, winClipboard{}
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

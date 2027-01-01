//go:build windows

package main

import (
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"pocketpower/agent/internal/server"
)

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

var (
	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGetDiskFreeSpaceExW  = kernel32.NewProc("GetDiskFreeSpaceExW")
)

// winStats reads battery, CPU load and disk space with plain Win32 calls.
// CPU load is the busy time since the last call, so no timer is needed.
type winStats struct {
	mu                             sync.Mutex
	have                           bool
	prevIdle, prevKernel, prevUser uint64
}

func filetimeValue(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

func systemDriveRoot() *uint16 {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	root, _ := windows.UTF16PtrFromString(drive + `\`)
	return root
}

func (w *winStats) Stats() server.Stats {
	st := server.Stats{BatteryPercent: -1, BatteryPresent: false}

	var sps systemPowerStatus
	if r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&sps))); r != 0 {
		// BatteryFlag bit 7 (128) means "no system battery".
		if sps.BatteryFlag&128 == 0 && sps.BatteryLifePercent != 255 {
			st.BatteryPresent = true
			st.BatteryPercent = int(sps.BatteryLifePercent)
		}
		// Bit 3 (8) means charging. On a desktop this stays false.
		st.Charging = st.BatteryPresent && sps.BatteryFlag&8 != 0
	}

	var idle, kernel, user windows.Filetime
	if r, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	); r != 0 {
		i, k, u := filetimeValue(idle), filetimeValue(kernel), filetimeValue(user)
		w.mu.Lock()
		if w.have {
			di, dk, du := i-w.prevIdle, k-w.prevKernel, u-w.prevUser
			total := dk + du
			if total > 0 && di <= total {
				pct := int((total - di) * 100 / total)
				if pct < 0 {
					pct = 0
				}
				if pct > 100 {
					pct = 100
				}
				st.CPUPercent = pct
			}
		}
		w.prevIdle, w.prevKernel, w.prevUser = i, k, u
		w.have = true
		w.mu.Unlock()
	}

	var freeAvail, totalBytes, totalFree uint64
	if r, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(systemDriveRoot())),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	); r != 0 {
		st.DiskFreeMB = int64(freeAvail / (1 << 20))
		st.DiskTotalMB = int64(totalBytes / (1 << 20))
	}
	return st
}

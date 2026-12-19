// TechnoForge - makes calm songs and techno, and remixes tracker music files.
// Copyright 2026 Saliya Ruchiranga. Sponsored by digimetz (https://digimetz.com).
// Licensed under the MIT License; see the LICENSE file.

package main

// opendlg_windows.go - the normal Windows "Open" window (no extra library).

import (
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

type openFileName struct {
	structSize    uint32
	owner         uintptr
	instance      uintptr
	filter        *uint16
	customFilter  *uint16
	maxCustFilter uint32
	filterIndex   uint32
	file          *uint16
	maxFile       uint32
	fileTitle     *uint16
	maxFileTitle  uint32
	initialDir    *uint16
	title         *uint16
	flags         uint32
	fileOffset    uint16
	fileExtension uint16
	defExt        *uint16
	custData      uintptr
	hook          uintptr
	templateName  *uint16
	pvReserved    uintptr
	dwReserved    uint32
	flagsEx       uint32
}

// openFolder shows a folder in Windows Explorer.
func openFolder(path string) error { return exec.Command("explorer.exe", path).Start() }

// openURL opens the web browser.
func openURL(url string) error {
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start()
}

const canOpenDialog = true

// openSongDialog blocks until the user picks a file ("" = cancelled).
// Call it from a goroutine.
func openSongDialog() string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u16 := func(s string) *uint16 { // may contain \x00 separators
		var u []uint16
		for _, c := range s {
			u = append(u, uint16(c)) // ASCII only
		}
		u = append(u, 0, 0)
		return &u[0]
	}
	owner, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("GetForegroundWindow").Call()
	buf := make([]uint16, 4096)
	o := openFileName{
		owner:   owner,
		filter:  u16("Tracker songs (*.xm *.mod *.it)\x00*.xm;*.mod;*.it\x00All files\x00*.*\x00"),
		file:    &buf[0],
		maxFile: uint32(len(buf)),
		title:   u16("Open a song you like"),
		// explorer style, file must exist, hide read-only, keep the working folder
		flags: 0x00080000 | 0x00001000 | 0x00000800 | 0x00000004 | 0x00000008,
	}
	o.structSize = uint32(unsafe.Sizeof(o))
	ok, _, _ := syscall.NewLazyDLL("comdlg32.dll").NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(buf)
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

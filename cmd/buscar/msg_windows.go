//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// showError muestra un cuadro de mensaje (el ejecutable de Windows no tiene consola).
func showError(msg string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	box := user32.NewProc("MessageBoxW")
	t, _ := syscall.UTF16PtrFromString(msg)
	c, _ := syscall.UTF16PtrFromString("BUSCAR")
	box.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x10)
}

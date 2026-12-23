//go:build windows

package winui

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW = advapi32.NewProc("RegDeleteValueW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyCurrentUser = 0x80000001
	keyQueryValue   = 0x0001
	keySetValue     = 0x0002
	regSZ           = 1
	runKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName    = `Gauge`
)

func IsAutostartEnabled() bool {
	subKey, _ := syscall.UTF16PtrFromString(runKeyPath)
	valName, _ := syscall.UTF16PtrFromString(runValueName)
	var hKey uintptr
	r1, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		0,
		keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	var typ uint32
	var cbData uint32
	r2, _, _ := procRegQueryValueEx.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&cbData)),
	)
	return r2 == 0 && cbData > 0
}

func SetAutostartEnabled(enable bool) error {
	subKey, _ := syscall.UTF16PtrFromString(runKeyPath)
	valName, _ := syscall.UTF16PtrFromString(runValueName)
	var hKey uintptr
	r1, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		0,
		keySetValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 {
		return syscall.Errno(r1)
	}
	defer procRegCloseKey.Call(hKey)

	if !enable {
		r2, _, _ := procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valName)))
		if r2 != 0 && r2 != 2 { // 2 = ERROR_FILE_NOT_FOUND
			return syscall.Errno(r2)
		}
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := `"` + exe + `"`
	u16, _ := syscall.UTF16FromString(cmd)
	r2, _, _ := procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)*2),
	)
	if r2 != 0 {
		return syscall.Errno(r2)
	}
	return nil
}

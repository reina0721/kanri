//go:build windows

package winint

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	creduiDLL                    = windows.NewLazySystemDLL("credui.dll")
	procCredUIPromptForWinCredsW = creduiDLL.NewProc("CredUIPromptForWindowsCredentialsW")
	ole32DLL                     = windows.NewLazySystemDLL("ole32.dll")
	procCoTaskMemFree            = ole32DLL.NewProc("CoTaskMemFree")
)

type credUIInfoW struct {
	Size        uint32
	HwndParent  uintptr
	MessageText *uint16
	CaptionText *uint16
	HbmBanner   uintptr
}

const (
	credUIWinGeneric               = 0x00000001
	credUIWinEnumerateCurrentUser  = 0x00000200
	winErrCancelled                = 1223
)

// IsWindowsHelloAvailable reports whether Windows Security / Windows Hello CredUI is available.
func IsWindowsHelloAvailable() bool {
	return creduiDLL.Load() == nil && procCredUIPromptForWinCredsW.Find() == nil
}

// PromptWindowsHello opens the native Windows Security / Windows Hello verification dialog
// (PIN, fingerprint, or facial recognition for the currently signed-in Windows user).
func PromptWindowsHello(title, message string) (bool, error) {
	if !IsWindowsHelloAvailable() {
		return false, ErrHelloUnavailable
	}
	if title == "" {
		title = "Kanri Desktop Security"
	}
	if message == "" {
		message = "Verify your identity with Windows Hello to unlock sensitive spaces."
	}
	titlePtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return false, err
	}
	msgPtr, err := windows.UTF16PtrFromString(message)
	if err != nil {
		return false, err
	}
	info := credUIInfoW{
		Size:        uint32(unsafe.Sizeof(credUIInfoW{})),
		HwndParent:  getHelloParentHWND(),
		CaptionText: titlePtr,
		MessageText: msgPtr,
	}
	var authPackage uint32
	var outBuf uintptr
	var outSize uint32
	var save int32

	ret, _, _ := procCredUIPromptForWinCredsW.Call(
		uintptr(unsafe.Pointer(&info)),
		0,
		uintptr(unsafe.Pointer(&authPackage)),
		0,
		0,
		uintptr(unsafe.Pointer(&outBuf)),
		uintptr(unsafe.Pointer(&outSize)),
		uintptr(unsafe.Pointer(&save)),
		credUIWinGeneric|credUIWinEnumerateCurrentUser,
	)
	if outBuf != 0 && procCoTaskMemFree.Find() == nil {
		_, _, _ = procCoTaskMemFree.Call(outBuf)
	}
	switch ret {
	case 0:
		return true, nil
	case winErrCancelled:
		return false, ErrHelloCanceled
	default:
		return false, fmt.Errorf("windows hello prompt failed (code %d)", ret)
	}
}

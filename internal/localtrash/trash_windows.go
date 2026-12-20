//go:build windows

package localtrash

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32                  = windows.NewLazySystemDLL("ole32.dll")
	shell32                = windows.NewLazySystemDLL("shell32.dll")
	coCreateInstance       = ole32.NewProc("CoCreateInstance")
	shCreateItemFromParsed = shell32.NewProc("SHCreateItemFromParsingName")

	clsidFileOperation = windows.GUID{Data1: 0x3ad05575, Data2: 0x8857, Data3: 0x4850, Data4: [8]byte{0x92, 0x77, 0x11, 0xb8, 0x5b, 0xdb, 0x8e, 0x09}}
	iidFileOperation   = windows.GUID{Data1: 0x947aab5f, Data2: 0x0a5c, Data3: 0x4c13, Data4: [8]byte{0xb4, 0xd6, 0x4b, 0xf7, 0x83, 0x6f, 0xc9, 0xf8}}
	iidShellItem       = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
)

// The IFileOperation methods by their place in its table, and the flags that
// make it recycle or fail: never delete for good, never ask anybody anything.
const (
	slotRelease           = 2
	slotSetOperationFlags = 5
	slotDeleteItem        = 18
	slotPerformOperations = 21
	slotAnyAborted        = 22

	changedMode        = 0x80010106
	clsctxInprocServer = 0x1
	fofAllowUndo       = 0x40
	fofNoUI            = 0x614
	fofxRecycleOnly    = 0x80000
	fofxEarlyFailure   = 0x100000
)

func Trash(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if !keepsRecycleBin(abs) {
		return ErrUnavailable
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	switch err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); {
	case err == nil, errors.Is(err, syscall.Errno(windows.S_FALSE)):
		defer windows.CoUninitialize()
	case errors.Is(err, syscall.Errno(changedMode)):
	default:
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	var operation *com
	if hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOperation)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidFileOperation)), uintptr(unsafe.Pointer(&operation))); failed(hr) {
		return fmt.Errorf("%w: the Recycle Bin is not reachable (%#x)", ErrUnavailable, hr)
	}
	defer operation.call(slotRelease)

	name, err := windows.UTF16PtrFromString(abs)
	if err != nil {
		return err
	}
	var item *com
	if hr, _, _ := shCreateItemFromParsed.Call(uintptr(unsafe.Pointer(name)), 0,
		uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item))); failed(hr) {
		return fmt.Errorf("the Recycle Bin cannot find %s (%#x)", abs, hr)
	}
	defer item.call(slotRelease)

	if hr := operation.call(slotSetOperationFlags, fofAllowUndo|fofNoUI|fofxRecycleOnly|fofxEarlyFailure); failed(hr) {
		return fmt.Errorf("%w: %#x", ErrUnavailable, hr)
	}
	if hr := operation.call(slotDeleteItem, uintptr(unsafe.Pointer(item)), 0); failed(hr) {
		return fmt.Errorf("the Recycle Bin refused %s (%#x)", abs, hr)
	}
	if hr := operation.call(slotPerformOperations); failed(hr) {
		return fmt.Errorf("%w: %s cannot be recycled (%#x)", ErrUnavailable, abs, hr)
	}
	var aborted int32
	if hr := operation.call(slotAnyAborted, uintptr(unsafe.Pointer(&aborted))); failed(hr) || aborted != 0 {
		return fmt.Errorf("%w: %s was not recycled", ErrUnavailable, abs)
	}
	return nil
}

// com is a COM object as Windows hands one over: a pointer to its table of
// methods.
type com struct{ table *[32]uintptr }

func (o *com) call(slot int, args ...uintptr) uintptr {
	hr, _, _ := syscall.SyscallN(o.table[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hr
}

func failed(hr uintptr) bool { return int32(hr) < 0 }

func keepsRecycleBin(abs string) bool {
	volume := filepath.VolumeName(abs)
	if volume == "" || len(volume) > 2 {
		return false
	}
	root, err := windows.UTF16PtrFromString(volume + `\`)
	if err != nil {
		return false
	}
	return windows.GetDriveType(root) == windows.DRIVE_FIXED
}

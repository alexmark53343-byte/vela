//go:build windows

package win

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	ole32               = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx  = ole32.NewProc("CoInitializeEx")
	procCoUninitialize  = ole32.NewProc("CoUninitialize")
	procCoCreateInst    = ole32.NewProc("CoCreateInstance")
	procSHGetFolderPath = shell32.NewProc("SHGetFolderPathW")
)

// COM identifiers for the shell link object. A .lnk is a documented but fiddly
// binary format; asking the shell to write one is both shorter and correct.
var (
	clsidShellLink = GUID{0x00021401, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLinkW  = GUID{0x000214F9, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile = GUID{0x0000010b, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

const (
	coinitApartmentThreaded = 0x2
	clsctxInprocServer      = 0x1

	csidlDesktop  = 0x0000
	csidlPrograms = 0x0002
)

type iUnknownVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
}

type iShellLinkWVtbl struct {
	iUnknownVtbl
	GetPath             uintptr
	GetIDList           uintptr
	SetIDList           uintptr
	GetDescription      uintptr
	SetDescription      uintptr
	GetWorkingDirectory uintptr
	SetWorkingDirectory uintptr
	GetArguments        uintptr
	SetArguments        uintptr
	GetHotkey           uintptr
	SetHotkey           uintptr
	GetShowCmd          uintptr
	SetShowCmd          uintptr
	GetIconLocation     uintptr
	SetIconLocation     uintptr
	SetRelativePath     uintptr
	Resolve             uintptr
	SetPath             uintptr
}

type iShellLinkW struct{ vtbl *iShellLinkWVtbl }

type iPersistFileVtbl struct {
	iUnknownVtbl
	GetClassID uintptr
	IsDirty    uintptr
	Load       uintptr
	Save       uintptr
	// SaveCompleted is never called here, but the slot has to exist for the
	// offsets after it to line up.
	SaveCompleted uintptr
	GetCurFile    uintptr
}

type iPersistFile struct{ vtbl *iPersistFileVtbl }

// knownFolder resolves a shell folder by CSIDL.
func knownFolder(csidl int) (string, error) {
	buf := make([]uint16, 260)
	r, _, _ := procSHGetFolderPath.Call(0, uintptr(csidl), 0, 0,
		uintptr(unsafe.Pointer(&buf[0])))
	if r != 0 {
		return "", fmt.Errorf("could not locate that folder")
	}
	return syscall.UTF16ToString(buf), nil
}

// DesktopPath is the current user's Desktop.
func DesktopPath() (string, error) { return knownFolder(csidlDesktop) }

// StartMenuPath is the current user's Start Menu programs folder.
func StartMenuPath() (string, error) { return knownFolder(csidlPrograms) }

// CreateShortcut writes a .lnk pointing at target.
//
// Building the link through the shell rather than by hand means the result is a
// real shortcut with a working icon, not an approximation of the file format.
func CreateShortcut(linkPath, target, description, iconPath string) error {
	if _, err := os.Stat(target); err != nil {
		return fmt.Errorf("the application is not where the shortcut would point")
	}
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		return err
	}

	// COM is per-thread; the whole operation stays on this one.
	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	// S_FALSE means it was already initialised on this thread, which is fine.
	if hr != 0 && hr != 1 {
		return fmt.Errorf("COM could not be started")
	}
	defer procCoUninitialize.Call()

	var link *iShellLinkW
	hr, _, _ = procCoCreateInst.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link)))
	if hr != 0 || link == nil {
		return fmt.Errorf("the shell refused to create a shortcut")
	}
	defer syscall.SyscallN(link.vtbl.Release, uintptr(unsafe.Pointer(link)))

	syscall.SyscallN(link.vtbl.SetPath, uintptr(unsafe.Pointer(link)),
		uintptr(unsafe.Pointer(utf16Ptr(target))))
	syscall.SyscallN(link.vtbl.SetWorkingDirectory, uintptr(unsafe.Pointer(link)),
		uintptr(unsafe.Pointer(utf16Ptr(filepath.Dir(target)))))
	if description != "" {
		syscall.SyscallN(link.vtbl.SetDescription, uintptr(unsafe.Pointer(link)),
			uintptr(unsafe.Pointer(utf16Ptr(description))))
	}
	if iconPath != "" {
		syscall.SyscallN(link.vtbl.SetIconLocation, uintptr(unsafe.Pointer(link)),
			uintptr(unsafe.Pointer(utf16Ptr(iconPath))), 0)
	}

	var persist *iPersistFile
	hr, _, _ = syscall.SyscallN(link.vtbl.QueryInterface, uintptr(unsafe.Pointer(link)),
		uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&persist)))
	if hr != 0 || persist == nil {
		return fmt.Errorf("the shortcut could not be saved")
	}
	defer syscall.SyscallN(persist.vtbl.Release, uintptr(unsafe.Pointer(persist)))

	hr, _, _ = syscall.SyscallN(persist.vtbl.Save, uintptr(unsafe.Pointer(persist)),
		uintptr(unsafe.Pointer(utf16Ptr(linkPath))), 1)
	if hr != 0 {
		return fmt.Errorf("the shortcut could not be written to %s", filepath.Dir(linkPath))
	}
	return nil
}

// ResolveShortcut reads the target an existing .lnk points at.
//
// The name a person uses and the name Windows runs are often unrelated:
// "CurseForge" is a shortcut to OverwolfLauncher.exe, and its windows run as
// Overwolf and OverwolfBrowser. Following the shortcut is the only way to get
// from what the user said to what is actually in the process table.
func ResolveShortcut(linkPath string) (string, error) {
	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if hr != 0 && hr != 1 {
		return "", fmt.Errorf("COM could not be started")
	}
	defer procCoUninitialize.Call()

	var link *iShellLinkW
	hr, _, _ = procCoCreateInst.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link)))
	if hr != 0 || link == nil {
		return "", fmt.Errorf("the shell refused to read the shortcut")
	}
	defer syscall.SyscallN(link.vtbl.Release, uintptr(unsafe.Pointer(link)))

	var persist *iPersistFile
	hr, _, _ = syscall.SyscallN(link.vtbl.QueryInterface, uintptr(unsafe.Pointer(link)),
		uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&persist)))
	if hr != 0 || persist == nil {
		return "", fmt.Errorf("the shortcut could not be opened")
	}
	defer syscall.SyscallN(persist.vtbl.Release, uintptr(unsafe.Pointer(persist)))

	// STGM_READ
	if hr, _, _ = syscall.SyscallN(persist.vtbl.Load, uintptr(unsafe.Pointer(persist)),
		uintptr(unsafe.Pointer(utf16Ptr(linkPath))), 0); hr != 0 {
		return "", fmt.Errorf("the shortcut could not be read")
	}

	buf := make([]uint16, 260)
	// SLGP_RAWPATH keeps environment variables unexpanded but avoids the
	// shell's own guessing; the caller only needs the executable name.
	syscall.SyscallN(link.vtbl.GetPath, uintptr(unsafe.Pointer(link)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)

	target := syscall.UTF16ToString(buf)
	if target == "" {
		return "", fmt.Errorf("the shortcut has no target")
	}
	return target, nil
}

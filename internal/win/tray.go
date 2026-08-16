//go:build windows

package win

import (
	"fmt"
	"unsafe"
)

// LoadIconFromFile loads an .ico from disk at the requested size. Size 0 asks
// Windows for the default shell size.
func LoadIconFromFile(path string, size int32) (HICON, error) {
	flags := uintptr(LR_LOADFROMFILE)
	if size == 0 {
		flags |= LR_DEFAULTSIZE
	}
	h, _, err := procLoadImageW.Call(0,
		uintptr(unsafe.Pointer(utf16Ptr(path))),
		IMAGE_ICON, uintptr(size), uintptr(size), flags)
	if h == 0 {
		return 0, fmt.Errorf("LoadImageW(%s): %w", path, err)
	}
	return HICON(h), nil
}

// DestroyIconHandle releases an icon created by LoadIconFromFile.
func DestroyIconHandle(h HICON) {
	if h != 0 {
		procDestroyIcon.Call(uintptr(h))
	}
}

// TrayIcon is the shell notification-area presence.
type TrayIcon struct {
	hwnd  HWND
	id    uint32
	icon  HICON
	added bool
}

// NewTrayIcon registers an icon in the notification area. hwnd receives
// WM_TRAYICON for mouse activity.
func NewTrayIcon(hwnd HWND, id uint32, icon HICON, tooltip string) (*TrayIcon, error) {
	t := &TrayIcon{hwnd: hwnd, id: id, icon: icon}
	nid := t.data(NIF_MESSAGE | NIF_ICON | NIF_TIP)
	copyUTF16(nid.SzTip[:], tooltip)
	r, _, err := procShellNotifyIconW.Call(NIM_ADD, uintptr(unsafe.Pointer(&nid)))
	if r == 0 {
		return nil, fmt.Errorf("Shell_NotifyIconW(NIM_ADD): %w", err)
	}
	t.added = true
	return t, nil
}

func (t *TrayIcon) data(flags uint32) NOTIFYICONDATA {
	nid := NOTIFYICONDATA{
		HWnd:             t.hwnd,
		UID:              t.id,
		UFlags:           flags,
		UCallbackMessage: WM_TRAYICON,
		HIcon:            t.icon,
	}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	return nid
}

// SetTooltip updates the hover text.
func (t *TrayIcon) SetTooltip(s string) {
	nid := t.data(NIF_TIP)
	copyUTF16(nid.SzTip[:], s)
	procShellNotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(&nid)))
}

// Remove withdraws the icon. Safe to call twice.
func (t *TrayIcon) Remove() {
	if t == nil || !t.added {
		return
	}
	nid := t.data(0)
	procShellNotifyIconW.Call(NIM_DELETE, uintptr(unsafe.Pointer(&nid)))
	t.added = false
}

// MenuItem is one row of the tray context menu. An empty Label renders a
// separator.
type MenuItem struct {
	ID       uint32
	Label    string
	Disabled bool
}

// Separator is the sentinel menu entry.
func Separator() MenuItem { return MenuItem{} }

// ShowContextMenu displays the tray menu at the cursor and returns the chosen
// item ID, or 0 if the user dismissed it.
//
// SetForegroundWindow before TrackPopupMenu is required, otherwise the menu
// sticks open when the user clicks elsewhere.
func ShowContextMenu(hwnd HWND, items []MenuItem) uint32 {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return 0
	}
	defer procDestroyMenu.Call(menu)

	for _, it := range items {
		if it.Label == "" {
			procAppendMenuW.Call(menu, MF_SEPARATOR, 0, 0)
			continue
		}
		flags := uintptr(MF_STRING)
		if it.Disabled {
			flags |= MF_GRAYED
		}
		procAppendMenuW.Call(menu, flags, uintptr(it.ID),
			uintptr(unsafe.Pointer(utf16Ptr(it.Label))))
	}

	var pt POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(uintptr(hwnd))
	cmd, _, _ := procTrackPopupMenu.Call(menu,
		TPM_RIGHTBUTTON|TPM_RETURNCMD|TPM_NONOTIFY,
		uintptr(pt.X), uintptr(pt.Y), 0, uintptr(hwnd), 0)
	// Nudge the queue so the menu closes cleanly.
	procPostMessageW.Call(uintptr(hwnd), 0, 0, 0)
	return uint32(cmd)
}

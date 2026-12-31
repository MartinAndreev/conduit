package tray

import (
	"bytes"

	"fmt"
	"image/png"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	procAppendMenu       = user32.NewProc("AppendMenuW")
	procCreateIcon       = user32.NewProc("CreateIconFromResourceEx")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procCreateWindow     = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procDestroyIcon      = user32.NewProc("DestroyIcon")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procFindWindow       = user32.NewProc("FindWindowW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procPostMessage      = user32.NewProc("PostMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procRegisterClass    = user32.NewProc("RegisterClassExW")
	procRegisterMessage  = user32.NewProc("RegisterWindowMessageW")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procUnregisterClass  = user32.NewProc("UnregisterClassW")
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
)

const (
	wmNull        = 0x0000
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmContextMenu = 0x007B
	wmApp         = 0x8000
	wmIcon        = wmApp + 1
	ninSelect     = 0x0400
	ninKeySelect  = 0x0401

	nimAdd        = 0
	nimDelete     = 2
	nimSetVersion = 4
	nifMessage    = 0x01
	nifIcon       = 0x02
	nifTip        = 0x04
	nifShowTip    = 0x80
	iconVersion   = 4

	mfString        = 0x000
	mfSeparator     = 0x800
	tpmRightButton  = 0x002
	tpmNoNotify     = 0x080
	tpmReturnCmd    = 0x100
	smallIconWidth  = 49
	iconFormat      = 0x00030000
	pictureIsAnIcon = 1
)

type windowClass struct {
	size, style          uint32
	proc                 uintptr
	classExtra, winExtra int32
	instance             windows.Handle
	icon, cursor, brush  windows.Handle
	menuName, className  *uint16
	smallIcon            windows.Handle
}

type notifyIcon struct {
	size            uint32
	window          windows.Handle
	id, flags       uint32
	callback        uint32
	icon            windows.Handle
	tip             [128]uint16
	state, stateBit uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guid            windows.GUID
	balloon         windows.Handle
}

type message struct {
	window  windows.Handle
	id      uint32
	wparam  uintptr
	lparam  uintptr
	time    uint32
	x, y    int32
	private uint32
}

// Icon is shown until Close.
type Icon struct {
	menu   menu
	on     Handler
	window windows.Handle
	data   notifyIcon
	// barCreated is sent to all windows when the taskbar starts again without icons.
	barCreated uint32
	done       chan struct{}
}

// Available is false for a session without a taskbar, like the one of a service.
func Available() bool {
	name, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	bar, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(name)), 0)
	return bar != 0
}

func Show(name string, icon []byte, groups [][]Item, on Handler) (*Icon, error) {
	i := &Icon{on: on, done: make(chan struct{})}
	i.menu.set(groups)
	shown := make(chan error, 1)
	go func() {
		defer close(i.done)
		// A window belongs to the thread that made it, and only that one gets its messages.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		i.run(name, icon, shown)
	}()
	if err := <-shown; err != nil {
		<-i.done
		return nil, err
	}
	return i, nil
}

func (i *Icon) SetMenu(groups [][]Item) { i.menu.set(groups) }

// Close takes the icon away. Otherwise it stays until the pointer goes over it.
func (i *Icon) Close() {
	_, _, _ = procPostMessage.Call(uintptr(i.window), wmClose, 0, 0)
	<-i.done
}

func (i *Icon) run(name string, icon []byte, shown chan<- error) {
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		shown <- err
		return
	}
	picture, err := loadIcon(icon)
	if err != nil {
		shown <- err
		return
	}
	defer procDestroyIcon.Call(uintptr(picture))

	className, _ := windows.UTF16PtrFromString(fmt.Sprintf("ConduitTray%p", i))
	class := windowClass{proc: windows.NewCallback(i.receive), instance: instance, className: className}
	class.size = uint32(unsafe.Sizeof(class))
	if atom, _, err := procRegisterClass.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		shown <- fmt.Errorf("register the window of the icon: %w", err)
		return
	}
	defer procUnregisterClass.Call(uintptr(unsafe.Pointer(className)), uintptr(instance))

	created, _ := windows.UTF16PtrFromString("TaskbarCreated")
	barCreated, _, _ := procRegisterMessage.Call(uintptr(unsafe.Pointer(created)))
	i.barCreated = uint32(barCreated)

	// It is never visible. A message-only window would not hear about a new taskbar.
	window, _, err := procCreateWindow.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if window == 0 {
		shown <- fmt.Errorf("create the window of the icon: %w", err)
		return
	}
	i.window = windows.Handle(window)
	i.data = notifyIcon{window: i.window, id: 1, flags: nifMessage | nifIcon | nifTip | nifShowTip, callback: wmIcon, icon: picture, version: iconVersion}
	i.data.size = uint32(unsafe.Sizeof(i.data))
	tip, _ := windows.UTF16FromString(name)
	copy(i.data.tip[:len(i.data.tip)-1], tip)
	if err := i.add(); err != nil {
		_, _, _ = procDestroyWindow.Call(window)
		shown <- err
	} else {
		shown <- nil
	}

	for {
		var next message
		got, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&next)), 0, 0, 0)
		if int32(got) <= 0 {
			return
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&next)))
		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&next)))
	}
}

func (i *Icon) add() error {
	if ok, _, err := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&i.data))); ok == 0 {
		return fmt.Errorf("show the icon: %w", err)
	}
	_, _, _ = procShellNotifyIcon.Call(nimSetVersion, uintptr(unsafe.Pointer(&i.data)))
	return nil
}

func (i *Icon) receive(window windows.Handle, id uint32, wparam, lparam uintptr) uintptr {
	switch {
	case id == wmIcon:
		switch lparam & 0xffff {
		case ninSelect, ninKeySelect:
			go i.on.Open()
		case wmContextMenu:
			i.showMenu(int32(int16(wparam)), int32(int16(wparam>>16)))
		}
		return 0
	case id == wmClose:
		_, _, _ = procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&i.data)))
		_, _, _ = procDestroyWindow.Call(uintptr(window))
		return 0
	case id == wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	case i.barCreated != 0 && id == i.barCreated:
		_ = i.add()
		return 0
	}
	result, _, _ := procDefWindowProc.Call(uintptr(window), uintptr(id), wparam, lparam)
	return result
}

func (i *Icon) showMenu(x, y int32) {
	popup, _, _ := procCreatePopupMenu.Call()
	if popup == 0 {
		return
	}
	defer procDestroyMenu.Call(popup)
	for at, group := range i.menu.get() {
		if at > 0 {
			_, _, _ = procAppendMenu.Call(popup, mfSeparator, 0, 0)
		}
		for _, item := range group {
			// One ampersand would underline the letter after it.
			title, _ := windows.UTF16PtrFromString(strings.ReplaceAll(item.Title, "&", "&&"))
			_, _, _ = procAppendMenu.Call(popup, mfString, uintptr(item.ID), uintptr(unsafe.Pointer(title)))
		}
	}
	// Without the two calls around it the menu stays open after a click elsewhere.
	_, _, _ = procSetForeground.Call(uintptr(i.window))
	chosen, _, _ := procTrackPopupMenu.Call(popup, tpmReturnCmd|tpmNoNotify|tpmRightButton, uintptr(x), uintptr(y), 0, uintptr(i.window), 0)
	_, _, _ = procPostMessage.Call(uintptr(i.window), wmNull, 0, 0)
	if chosen != 0 {
		go i.on.Item(int(chosen))
	}
}

func loadIcon(icon []byte) (windows.Handle, error) {
	picture, err := decode(icon)
	if err != nil {
		return 0, err
	}
	size, _, _ := procGetSystemMetrics.Call(smallIconWidth)
	if size == 0 {
		size = 16
	}
	var data bytes.Buffer
	if err := png.Encode(&data, scaled(picture, int(size))); err != nil {
		return 0, err
	}
	handle, _, err := procCreateIcon.Call(uintptr(unsafe.Pointer(&data.Bytes()[0])), uintptr(data.Len()), pictureIsAnIcon, iconFormat, size, size, 0)
	if handle == 0 {
		return 0, fmt.Errorf("load the icon: %w", err)
	}
	return windows.Handle(handle), nil
}

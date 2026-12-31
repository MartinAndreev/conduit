package tray

import (
	"os"
	"testing"
	"time"
	"unsafe"
)

func appIcon(t *testing.T) []byte {
	t.Helper()
	icon, err := os.ReadFile("../../../../cmd/conduit-gui/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	return icon
}

func TestSizesAreTheOnesOfWindows(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("only for 64 bits")
	}
	if got := unsafe.Sizeof(notifyIcon{}); got != 976 {
		t.Errorf("NOTIFYICONDATAW has %d bytes", got)
	}
	if got := unsafe.Sizeof(windowClass{}); got != 80 {
		t.Errorf("WNDCLASSEXW has %d bytes", got)
	}
}

func TestLoadsTheIcon(t *testing.T) {
	picture, err := loadIcon(appIcon(t))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = procDestroyIcon.Call(uintptr(picture))
}

func TestIconInTheTaskbar(t *testing.T) {
	if !Available() {
		t.Skip("this session has no taskbar")
	}
	opened, chosen := make(chan struct{}, 1), make(chan int, 1)
	icon, err := Show("Conduit", appIcon(t), [][]Item{{{1, "Open"}}, {{2, "Quit && more"}}}, Handler{
		Open: func() { opened <- struct{}{} },
		Item: func(id int) { chosen <- id },
	})
	if err != nil {
		t.Fatal(err)
	}
	send := func(id uint32, lparam uintptr) {
		_, _, _ = procPostMessage.Call(uintptr(icon.window), uintptr(id), 0, lparam)
	}
	send(wmIcon, ninSelect)
	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Error("a click did not open")
	}

	// The menu takes the keys: down to the first row, up to the last one, and Enter.
	send(wmIcon, wmContextMenu)
	time.Sleep(500 * time.Millisecond)
	const wmKeyDown, up, enter = 0x0100, 0x26, 0x0D
	_, _, _ = procPostMessage.Call(uintptr(icon.window), wmKeyDown, up, 0)
	_, _, _ = procPostMessage.Call(uintptr(icon.window), wmKeyDown, enter, 0)
	select {
	case id := <-chosen:
		if id != 2 {
			t.Errorf("the menu gave %d", id)
		}
	case <-time.After(5 * time.Second):
		t.Error("the menu gave nothing")
		const wmCancelMode = 0x001F
		send(wmCancelMode, 0)
	}

	send(icon.barCreated, 0) // The taskbar started again. The icon is still there, so it can't be added twice.
	icon.SetMenu(nil)
	icon.Close()
}

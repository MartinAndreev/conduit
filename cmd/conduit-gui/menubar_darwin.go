//go:build desktop && darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
#include "menubar_darwin.h"
*/
import "C"
import (
	"sync/atomic"
	"unsafe"
)

// hasMenuBar also means that closing the window only hides it, because the menu
// brings it back and can quit.
func hasMenuBar() bool { return true }

var menuBarClicked atomic.Pointer[func(menuAction)]

// showMenuBar puts the groups in the menu of the icon in the menu bar, in the place of
// the ones before.
func showMenuBar(groups [][]menuItem, clicked func(menuAction)) error {
	menuBarClicked.Store(&clicked)
	C.conduitMenuBarClear()
	for i, group := range groups {
		if i > 0 {
			C.conduitMenuBarAddSeparator()
		}
		for _, item := range group {
			title := C.CString(item.title)
			C.conduitMenuBarAddItem(C.int(item.action), title)
			C.free(unsafe.Pointer(title))
		}
	}
	return nil
}

// closeMenuBar has nothing to do, because the icon goes away with the program.
func closeMenuBar() {}

//export goMenuBarClicked
func goMenuBarClicked(action C.int) {
	if clicked := menuBarClicked.Load(); clicked != nil {
		// The main thread has to stay free for the window and the dialogs.
		go (*clicked)(menuAction(action))
	}
}

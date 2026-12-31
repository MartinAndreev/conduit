//go:build desktop && !darwin

package main

import (
	"sync"
	"sync/atomic"

	"github.com/MartinAndreev/conduit/internal/presentation/gui/tray"
)

var menuBar struct {
	mu      sync.Mutex
	icon    *tray.Icon
	clicked atomic.Pointer[func(menuAction)]
}

// hasMenuBar also means that closing the window only hides it, because the menu
// brings it back and can quit. Some Linux desktops have no place for the icon.
func hasMenuBar() bool { return tray.Available() }

// showMenuBar puts the groups in the menu of the icon beside the clock, in the place of
// the ones before.
func showMenuBar(groups [][]menuItem, clicked func(menuAction)) error {
	menuBar.mu.Lock()
	defer menuBar.mu.Unlock()
	menuBar.clicked.Store(&clicked)
	items := make([][]tray.Item, len(groups))
	for i, group := range groups {
		for _, item := range group {
			items[i] = append(items[i], tray.Item{ID: int(item.action), Title: item.title})
		}
	}
	if menuBar.icon != nil {
		menuBar.icon.SetMenu(items)
		return nil
	}
	icon, err := tray.Show("Conduit", appIcon, items, tray.Handler{
		Open: func() { (*menuBar.clicked.Load())(menuOpen) },
		Item: func(id int) { (*menuBar.clicked.Load())(menuAction(id)) },
	})
	menuBar.icon = icon
	return err
}

func closeMenuBar() {
	menuBar.mu.Lock()
	defer menuBar.mu.Unlock()
	if menuBar.icon != nil {
		menuBar.icon.Close()
		menuBar.icon = nil
	}
}

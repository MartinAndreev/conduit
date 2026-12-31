//go:build desktop

package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	goruntime "runtime"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	app "github.com/MartinAndreev/conduit/internal/app/localdaemon"
	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
)

// menuEvent asks the page for something that only it can do.
const menuEvent = "app:menu"

type menuAction int

const (
	menuOpen menuAction = iota + 1
	menuSettings
	menuUpdates
	menuQuitAll
	menuQuit
)

type menuItem struct {
	action menuAction
	title  string
}

// menuOf has no "quit completely" when the daemon belongs to somebody else.
func menuOf(locale i18n.Locale, ownDaemon bool) [][]menuItem {
	item := func(action menuAction, key string) menuItem { return menuItem{action, i18n.T(locale, key)} }
	quit := []menuItem{item(menuQuit, "menu.quit")}
	if ownDaemon {
		quit = append([]menuItem{item(menuQuitAll, "menu.quit_all")}, quit...)
	}
	return [][]menuItem{
		{item(menuOpen, "menu.open")},
		{item(menuSettings, "menu.settings"), item(menuUpdates, "menu.updates")},
		quit,
	}
}

// SetLanguage gives the menu the language that the user chose in the page.
func (a *App) SetLanguage(language string) {
	if a.inMenuBar {
		_ = a.showMenu(i18n.Normalize(language))
	}
}

func (a *App) showMenu(locale i18n.Locale) error {
	return showMenuBar(menuOf(locale, a.localDaemon != nil), func(action menuAction) { a.onMenu(action, locale) })
}

func (a *App) onMenu(action menuAction, locale i18n.Locale) {
	if a.ctx == nil {
		return
	}
	switch action {
	case menuOpen:
		a.showWindow()
	case menuSettings:
		a.showWindow()
		runtime.EventsEmit(a.ctx, menuEvent, "settings")
	case menuUpdates:
		a.showWindow()
		runtime.EventsEmit(a.ctx, menuEvent, "updates")
	case menuQuitAll:
		a.quitAll(locale)
	case menuQuit:
		runtime.Quit(a.ctx)
	}
}

func (a *App) showWindow() {
	runtime.Show(a.ctx)
	if goruntime.GOOS != "windows" {
		// There WindowShow does it, and this one would also make a maximised window small.
		runtime.WindowUnminimise(a.ctx)
	}
	runtime.WindowShow(a.ctx)
}

// singleWindow brings the hidden window back when the user starts Conduit again. macOS
// does that itself. Each data folder has its own window.
func singleWindow(dataDir string, show func()) *options.SingleInstanceLock {
	return &options.SingleInstanceLock{
		UniqueId:               fmt.Sprintf("conduit-%x", sha256.Sum256([]byte(dataDir)))[:24],
		OnSecondInstanceLaunch: func(options.SecondInstanceData) { show() },
	}
}

// confirm asks a question. Only macOS lets the buttons have other names than yes and no.
func confirm(ctx context.Context, title, message, yes, no string) (bool, error) {
	question := runtime.MessageDialogOptions{Type: runtime.QuestionDialog, Title: title, Message: message, DefaultButton: "No"}
	if goruntime.GOOS == "darwin" {
		question.Type, question.Buttons = runtime.WarningDialog, []string{yes, no}
		question.DefaultButton, question.CancelButton = yes, no
	} else {
		yes = "Yes"
	}
	answer, err := runtime.MessageDialog(ctx, question)
	return err == nil && answer == yes, err
}

// quitAll also stops the daemon, and with it agents and terminals, so it asks first.
func (a *App) quitAll(locale i18n.Locale) {
	if a.localDaemon == nil || !a.quitting.CompareAndSwap(false, true) {
		return
	}
	defer a.quitting.Store(false)

	a.showWindow()
	yes, err := confirm(a.ctx, i18n.T(locale, "quit_all.title"),
		quitAllMessage(locale, a.localDaemon.Work(a.ctx), a.unsavedFiles.Load()),
		i18n.T(locale, "quit_all.yes"), i18n.T(locale, "quit_all.no"))
	if err != nil {
		slog.Warn("the question before quitting was not shown", "error", err)
	}
	if !yes {
		return
	}
	// Agents get time to end, and the page has nothing to show without a daemon.
	runtime.Hide(a.ctx)
	if err := a.localDaemon.Stop(context.WithoutCancel(a.ctx)); err != nil {
		a.showWindow()
		_, _ = runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{
			Type:    runtime.ErrorDialog,
			Title:   i18n.T(locale, "quit_all.failed"),
			Message: err.Error(),
		})
		return
	}
	runtime.Quit(a.ctx)
}

func quitAllMessage(locale i18n.Locale, work *app.Work, unsavedFiles bool) string {
	lines := []string{i18n.T(locale, "quit_all.message")}
	if work != nil && work.Agents > 0 {
		lines = append(lines, fmt.Sprintf(i18n.T(locale, "quit_all.agents"), work.Agents))
	}
	if work != nil && work.Terminals > 0 {
		lines = append(lines, fmt.Sprintf(i18n.T(locale, "quit_all.terminals"), work.Terminals))
	}
	if unsavedFiles {
		lines = append(lines, i18n.T(locale, "quit_all.unsaved"))
	}
	return strings.Join(lines, "\n")
}

//go:build desktop

package main

import (
	"context"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	app "github.com/MartinAndreev/conduit/internal/app/localdaemon"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/localdaemon"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
	"github.com/MartinAndreev/conduit/internal/updates"
)

const (
	localDaemonEvent = "daemon:local"

	// The first start of a version can have to change the data first.
	daemonStartTimeout = 60 * time.Second
	// More than the daemon gives its agents to end.
	daemonStopTimeout = 20 * time.Second
	daemonPoll        = 200 * time.Millisecond
)

// newLocalDaemon returns nil when the window uses a daemon that the user named.
func newLocalDaemon(installation updates.Installation, daemonURL string) (*app.Service, error) {
	if daemonURL != "" {
		return nil, nil
	}
	paths, err := lock.ResolvePaths(context.Background(), nil)
	if err != nil {
		return nil, err
	}
	return &app.Service{
		Host:         localdaemon.Host{Installation: installation, Paths: paths, Args: []string{"daemon"}},
		Version:      buildinfo.Version(),
		Development:  buildinfo.IsDevelopment(),
		StartTimeout: daemonStartTimeout,
		StopTimeout:  daemonStopTimeout,
		Poll:         daemonPoll,
	}, nil
}

type localDaemonStatus struct {
	app.Status
	Locale i18n.Locale `json:"locale"`
}

// LocalDaemon tells the page whether it can work. Without a service the daemon is
// somebody else's, and the page tries it.
func (a *App) LocalDaemon() localDaemonStatus {
	status := app.Status{State: app.StateReady, AppVersion: buildinfo.Version()}
	if a.localDaemon != nil {
		status = a.localDaemon.Status()
	}
	return localDaemonStatus{Status: status, Locale: a.locale}
}

// StartLocalDaemon tries again after a problem.
func (a *App) StartLocalDaemon() { a.withLocalDaemon((*app.Service).Ensure) }

// RestartLocalDaemon stops agents and terminals, so only a click of the user calls it.
func (a *App) RestartLocalDaemon() { a.withLocalDaemon((*app.Service).Restart) }

func (a *App) withLocalDaemon(do func(*app.Service, context.Context)) {
	if a.localDaemon != nil && a.ctx != nil {
		go do(a.localDaemon, a.ctx)
	}
}

// watchLocalDaemon has to come before the first start.
func (a *App) watchLocalDaemon() {
	if a.localDaemon == nil {
		return
	}
	a.localDaemon.Changed = func(status app.Status) {
		runtime.EventsEmit(a.ctx, localDaemonEvent, localDaemonStatus{Status: status, Locale: a.locale})
		if status.State == app.StateReady {
			a.wsBridge.TriggerReconnect()
		}
	}
}

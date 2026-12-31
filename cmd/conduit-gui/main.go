//go:build desktop

// conduit-gui is the native desktop composition root. CLI/TUI never imports Wails.
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	goruntime "runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/localdaemon"
	"github.com/MartinAndreev/conduit/internal/app/startup"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/presentation/gui/bridge"
	"github.com/MartinAndreev/conduit/internal/presentation/gui/views"
	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
	"github.com/MartinAndreev/conduit/internal/startupinfra"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed icon.png
var appIcon []byte

// App exposes only transport-safe presentation operations to JavaScript.
type App struct {
	ctx        context.Context
	bridge     *bridge.Bridge
	bootstrap  func() views.BootstrapConfig
	wsBridge      *daemonWSBridge
	termBridge    *terminalWSBridge
	browserBridge *browserWSBridge
	nativeWebView *nativeWebViewManager
	unsavedFiles  atomic.Bool
	quitting      atomic.Bool
	inMenuBar     bool
	localDaemon   *localdaemon.Service
	locale        i18n.Locale
}

func (a *App) Start() bridge.State                 { return a.bridge.Start() }
func (a *App) Snapshot() bridge.State              { return a.bridge.Snapshot() }
func (a *App) Retry() error                        { return a.bridge.Retry() }
func (a *App) Cancel()                             { a.bridge.Cancel() }
func (a *App) Wait() bridge.State                  { return a.bridge.Wait() }
func (a *App) Exit()                               { a.bridge.Exit() }
func (a *App) ExitNow()                            { a.bridge.ExitNow() }

// SetUnsavedFiles tells whether the editor has changes that are not in a file. An
// update does not close such a window.
func (a *App) SetUnsavedFiles(unsaved bool) { a.unsavedFiles.Store(unsaved) }
func (a *App) WSState() string {
	if a.wsBridge != nil {
		return a.wsBridge.State()
	}
	return "disconnected"
}
func (a *App) ReconnectWS() {
	// The daemon may be gone and not only the connection.
	a.StartLocalDaemon()
	if a.wsBridge != nil {
		a.wsBridge.TriggerReconnect()
	}
}
func (a *App) ToggleMaximise() {
	if a.ctx != nil {
		runtime.WindowToggleMaximise(a.ctx)
	}
}
func (a *App) AttachTerminal(terminalID string) error {
	if a.termBridge != nil {
		return a.termBridge.Attach(terminalID)
	}
	return fmt.Errorf("terminal bridge unavailable")
}
func (a *App) DetachTerminal(terminalID string) {
	if a.termBridge != nil {
		a.termBridge.Detach(terminalID)
	}
}
func (a *App) WriteTerminal(terminalID, data string) error {
	if a.termBridge != nil {
		return a.termBridge.Write(terminalID, data)
	}
	return fmt.Errorf("terminal bridge unavailable")
}
func (a *App) ResizeTerminal(terminalID string, cols, rows int) error {
	if a.termBridge != nil {
		return a.termBridge.Resize(terminalID, cols, rows)
	}
	return fmt.Errorf("terminal bridge unavailable")
}
func (a *App) AttachBrowserTab(tabID string) error {
	if a.browserBridge != nil {
		return a.browserBridge.Attach(tabID)
	}
	return fmt.Errorf("browser bridge unavailable")
}
func (a *App) DetachBrowserTab(tabID string) {
	if a.browserBridge != nil {
		a.browserBridge.Detach(tabID)
	}
}
func (a *App) SendBrowserInput(tabID string, event map[string]any) error {
	if a.browserBridge != nil {
		return a.browserBridge.SendInput(tabID, event)
	}
	return fmt.Errorf("browser bridge unavailable")
}
func (a *App) ResizeBrowserTab(tabID string, width, height int) error {
	if a.browserBridge != nil {
		return a.browserBridge.Resize(tabID, width, height)
	}
	return fmt.Errorf("browser bridge unavailable")
}
func (a *App) NativeBrowserAvailable() bool {
	return a.nativeWebView != nil && a.nativeWebView.Available()
}
func (a *App) NativeBrowserOpenTab(tabID, rawURL string) error {
	if a.nativeWebView == nil {
		return fmt.Errorf("native browser unavailable")
	}
	return a.nativeWebView.OpenTab(tabID, rawURL)
}
func (a *App) NativeBrowserSetBounds(tabID string, x, y, width, height float64, visible bool) {
	if a.nativeWebView != nil {
		a.nativeWebView.SetBounds(tabID, x, y, width, height, visible)
	}
}
func (a *App) NativeBrowserHideAll() {
	if a.nativeWebView != nil {
		a.nativeWebView.HideAll()
	}
}
func (a *App) NativeBrowserNavigate(tabID, rawURL string) error {
	if a.nativeWebView == nil {
		return fmt.Errorf("native browser unavailable")
	}
	return a.nativeWebView.Navigate(tabID, rawURL)
}
func (a *App) NativeBrowserBack(tabID string) {
	if a.nativeWebView != nil {
		a.nativeWebView.Back(tabID)
	}
}
func (a *App) NativeBrowserForward(tabID string) {
	if a.nativeWebView != nil {
		a.nativeWebView.Forward(tabID)
	}
}
func (a *App) NativeBrowserReload(tabID string) {
	if a.nativeWebView != nil {
		a.nativeWebView.Reload(tabID)
	}
}
func (a *App) NativeBrowserCloseTab(tabID string) {
	if a.nativeWebView != nil {
		a.nativeWebView.CloseTab(tabID)
	}
}
func (a *App) NativeBrowserClearData(tabID string) error {
	if a.nativeWebView == nil {
		return fmt.Errorf("native browser unavailable")
	}
	return a.nativeWebView.ClearData(tabID)
}
func (a *App) NativeBrowserSetAnnotateMode(tabID string, enabled bool) {
	if a.nativeWebView != nil {
		a.nativeWebView.SetAnnotateMode(tabID, enabled)
	}
}
func (a *App) NativeBrowserScreenshot(tabID string) (string, error) {
	if a.nativeWebView == nil {
		return "", fmt.Errorf("native browser unavailable")
	}
	return a.nativeWebView.Screenshot(tabID)
}
func (a *App) DaemonBootstrap() views.BootstrapConfig {
	if a.bootstrap != nil {
		return a.bootstrap()
	}
	return views.BootstrapConfig{Locale: i18n.English, Mode: "wails"}
}
func (a *App) OpenExternalURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("unsupported external URL scheme")
	}
	if a.ctx != nil {
		runtime.BrowserOpenURL(a.ctx, u.String())
		return nil
	}
	return fmt.Errorf("desktop runtime unavailable")
}

// OpenLocalPath opens a local file or directory with the operating system's
// default application (Finder/macOS `open`, Linux `xdg-open`, Windows handler).
func (a *App) OpenLocalPath(rawPath string) error {
	return openLocalPathOS(rawPath)
}

// RevealInFileManager highlights a local file in Finder / Explorer / file manager.
func (a *App) RevealInFileManager(rawPath string) error {
	return revealInFileManagerOS(rawPath)
}

// PickImageDataURL opens a native OS file picker for selecting an avatar image
// and returns it encoded as a compact base64 data URL (empty string if cancelled).
func (a *App) PickImageDataURL() (string, error) {
	return pickNativeImageDataURL(a.ctx)
}

// PickDirectory opens a native OS folder picker for selecting or creating a
// local project directory (returns empty string if cancelled).
func (a *App) PickDirectory() (string, error) {
	return pickNativeDirectory(a.ctx)
}

// AllowDesktopNotifications asks the user for permission when the system needs one
// (macOS). It returns when the user answers.
func (a *App) AllowDesktopNotifications() error {
	return allowNativeNotifications(a.ctx)
}

// SendDesktopNotification dispatches a native OS notification banner (macOS
// Notification Center, Linux notify-send, Windows toast).
func (a *App) SendDesktopNotification(title, subtitle, body string, playSound bool) error {
	return sendNativeDesktopNotification(a.ctx, title, subtitle, body, playSound)
}

// tellAboutUpdate is a dialog of the system, because no daemon runs that the page
// could ask.
func tellAboutUpdate(ctx context.Context, locale i18n.Locale, problem error) {
	_, _ = runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
		Type:    runtime.ErrorDialog,
		Title:   i18n.T(locale, "update.not_restored.title"),
		Message: i18n.T(locale, "update.not_restored.message") + "\n\n" + problem.Error(),
	})
}

func main() {
	fixture := flag.String("fixture", "", "synthetic startup for visual verification (ready, warnings, blocked, slow)")
	language := flag.String("lang", "en", "presentation language: en or bg")
	daemonURL := flag.String("daemon-url", "", "override daemon HTTP base URL (defaults to ~/.conduit/daemon.json)")
	daemonToken := flag.String("daemon-token", "", "override daemon Bearer token")
	serveAddr := flag.String("serve", "", "serve embedded React SPA over HTTP (e.g. 127.0.0.1:4310) instead of opening Wails window")
	flag.Parse()

	locale := i18n.Normalize(*language)

	resolveBoot := func() views.BootstrapConfig {
		if *daemonURL != "" {
			return views.BootstrapConfig{
				HTTPURL:   *daemonURL,
				AuthToken: *daemonToken,
				Locale:    locale,
				Mode:      "wails",
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if paths, err := lock.ResolvePaths(ctx, nil); err == nil {
			if info, rerr := lock.ReadDescriptor(ctx, paths.DescriptorFile); rerr == nil {
				return views.BootstrapConfig{
					HTTPURL:    info.HTTPURL,
					AuthToken:  info.AuthToken,
					InstanceID: string(info.InstanceID),
					Locale:     locale,
					Mode:       "wails",
				}
			}
		}
		return views.BootstrapConfig{Locale: locale, Mode: "wails"}
	}

	if *serveAddr != "" {
		host, _, splitErr := net.SplitHostPort(*serveAddr)
		if splitErr != nil || (host != "127.0.0.1" && !strings.EqualFold(host, "localhost") && host != "::1") {
			fmt.Fprintf(os.Stderr, "refusing non-loopback --serve address %q (use 127.0.0.1:<port> or localhost:<port>; for remote access enable Remote Access in Settings)\n", *serveAddr)
			os.Exit(2)
		}
		serveBoot := func() views.BootstrapConfig {
			b := resolveBoot()
			b.Mode = "proxy"
			return b
		}
		srv := &http.Server{
			Addr: *serveAddr,
			Handler: views.Handler(
				locale,
				views.WithBootstrapFunc(serveBoot),
				views.WithServeGuard(*serveAddr),
			),
			ReadHeaderTimeout: 5 * time.Second,
		}
		sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		go func() {
			<-sigCtx.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
		}()
		fmt.Fprintf(os.Stdout, "conduit-gui SPA listening on http://%s (daemon=%s)\n", *serveAddr, resolveBoot().HTTPURL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	installation, restart, updateErr := prepareInstallation()
	if restart {
		if err := updatesinfra.OpenWindow(installation); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	var initializer bridge.Initializer = startup.Service{
		Repository: startupinfra.Files{},
		Detector:   startupinfra.Detector{},
		Migrator:   startupinfra.Files{},
	}
	if *fixture != "" {
		var err error
		initializer, err = bridge.Fixture(*fixture)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}

	var appContext context.Context
	var forceClose atomic.Bool
	b := bridge.New(initializer, func(state bridge.State) {
		if appContext != nil {
			runtime.EventsEmit(appContext, "startup:state", state)
		}
	}, func() {
		forceClose.Store(true)
		runtime.Quit(appContext)
	})
	wsBridge := newDaemonWSBridge(resolveBoot)
	termBridge := newTerminalWSBridge(resolveBoot)
	browserBridge := newBrowserWSBridge(resolveBoot)
	nativeWebView := newNativeWebViewManager()
	localDaemon, err := newLocalDaemon(installation, *daemonURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	app := &App{
		localDaemon:   localDaemon,
		locale:        locale,
		bridge:        b,
		bootstrap:     resolveBoot,
		wsBridge:      wsBridge,
		termBridge:    termBridge,
		browserBridge: browserBridge,
		nativeWebView: nativeWebView,
	}

	app.inMenuBar = hasMenuBar()
	var settings *options.App
	settings = &options.App{
		Title:            "Conduit",
		Width:            1380,
		Height:           840,
		MinWidth:         680,
		MinHeight:        500,
		BackgroundColour: options.NewRGB(17, 20, 26),
		AssetServer: &assetserver.Options{
			Handler: views.Handler(locale, views.WithBootstrapFunc(resolveBoot)),
		},
		Bind: []interface{}{app},
		HideWindowOnClose: app.inMenuBar,
		Mac: &mac.Options{
			TitleBar: &mac.TitleBar{
				TitlebarAppearsTransparent: true,
				HideTitle:                  true,
				HideTitleBar:               false,
				FullSizeContent:            true,
				UseToolbar:                 false,
				HideToolbarSeparator:       true,
			},
			Appearance: mac.NSAppearanceNameDarkAqua,
			About: &mac.AboutInfo{
				Title:   "Conduit",
				Message: "Multi-Agent Local Coding Workbench",
				Icon:    appIcon,
			},
		},
		Linux: &linux.Options{
			Icon: appIcon,
		},
		OnStartup: func(ctx context.Context) {
			appContext = ctx
			app.ctx = ctx
			b.SetContext(ctx)
			applyDockIcon(appIcon)
			if app.inMenuBar {
				if err := app.showMenu(locale); err != nil {
					slog.Warn("there is no icon with a menu, so closing the window quits", "error", err)
					settings.HideWindowOnClose = false
				}
			}
			termBridge.SetContext(ctx)
			browserBridge.SetContext(ctx)
			nativeWebView.SetContext(ctx)
			app.watchLocalDaemon()
			app.StartLocalDaemon()
			wsBridge.Start(ctx)
			go closeForUpdate(ctx, installation, app.unsavedFiles.Load, func() {
				forceClose.Store(true)
				runtime.Quit(ctx)
			})
		},
		OnDomReady: func(ctx context.Context) {
			// A page that loads again has no drafts any more.
			app.unsavedFiles.Store(false)
			if updateErr != nil {
				go tellAboutUpdate(ctx, locale, updateErr)
				updateErr = nil
			}
		},
		OnShutdown: func(context.Context) {
			closeMenuBar()
			nativeWebView.CloseAll()
			browserBridge.StopAll()
			termBridge.StopAll()
			wsBridge.Stop()
		},
		OnBeforeClose: func(context.Context) bool {
			if forceClose.Load() {
				return false
			}
			return b.BeforeClose()
		},
	}
	if paths, err := lock.ResolvePaths(context.Background(), nil); err == nil && app.inMenuBar && goruntime.GOOS != "darwin" && *daemonURL == "" && *fixture == "" {
		settings.SingleInstanceLock = singleWindow(paths.DataDir, app.showWindow)
	}
	if err := wails.Run(settings); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

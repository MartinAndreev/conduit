//go:build desktop && windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	// notificationSender is the name that Windows shows. Its key and the icon are in
	// scripts/windows/installer.iss too.
	notificationSender    = "Conduit"
	notificationSenderKey = `Software\Classes\AppUserModelId\` + notificationSender
	// PowerShell needs several seconds for its first start on a slow computer.
	notificationTimeout = 20 * time.Second
)

// The texts come through the environment, so they never become part of the script.
const notificationScript = `$ErrorActionPreference = 'Stop'
try {
	[Console]::OutputEncoding = [Text.Encoding]::UTF8
	[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
	$xml = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
	$nodes = $xml.GetElementsByTagName('text')
	$nodes.Item(0).AppendChild($xml.CreateTextNode($env:CONDUIT_NOTIFY_TITLE)) | Out-Null
	$nodes.Item(1).AppendChild($xml.CreateTextNode($env:CONDUIT_NOTIFY_BODY)) | Out-Null
	$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
	[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($env:CONDUIT_NOTIFY_SENDER).Show($toast)
} catch {
	[Console]::Out.Write($_.Exception.Message)
	exit 1
}`

var registerSender = sync.OnceValue(func() error {
	icon := ""
	if folder, err := os.UserCacheDir(); err == nil {
		icon = filepath.Join(folder, "Conduit", "notification.png")
		err = os.MkdirAll(filepath.Dir(icon), 0o700)
		if err == nil {
			err = os.WriteFile(icon, appIcon, 0o600)
		}
		if err != nil {
			icon = "" // Windows then shows an icon of its own.
		}
	}
	return registerNotificationSender(notificationSenderKey, notificationSender, icon)
})

// registerNotificationSender tells Windows who sends. It may drop the notifications of
// a sender that it does not know, and reports no error.
func registerNotificationSender(path, name, icon string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("introduce Conduit to Windows: %w", err)
	}
	defer key.Close()
	err = key.SetStringValue("DisplayName", name)
	if icon != "" {
		err = errors.Join(err, key.SetStringValue("IconUri", icon))
	}
	return err
}

func allowNativeNotifications(context.Context) error { return nil }

func sendAppNotification(ctx context.Context, title, subtitle, body string, _ bool) (bool, error) {
	if err := registerSender(); err != nil {
		return true, err
	}
	if subtitle != "" {
		body = subtitle + " — " + body
	}
	return true, showNotification(ctx, notificationSender, title, body)
}

func showNotification(ctx context.Context, sender, title, body string) error {
	ctx, cancel := context.WithTimeout(ctx, notificationTimeout)
	defer cancel()
	_, err := runHiddenPowerShell(ctx, notificationScript,
		"CONDUIT_NOTIFY_SENDER="+sender,
		"CONDUIT_NOTIFY_TITLE="+title,
		"CONDUIT_NOTIFY_BODY="+body,
	)
	if err != nil {
		return fmt.Errorf("windows notification failed: %w", err)
	}
	return nil
}

// runHiddenPowerShell keeps the console of PowerShell out of sight. This program has
// no console to share, so Windows would open a window for it.
func runHiddenPowerShell(ctx context.Context, script string, environment ...string) (string, error) {
	program, err := exec.LookPath("powershell")
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, program, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(cmd.Environ(), environment...)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("%w (%.300s)", err, text)
	}
	return text, nil
}

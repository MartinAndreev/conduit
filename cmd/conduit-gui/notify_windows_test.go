//go:build desktop && windows

package main

import (
	"context"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestPowerShellOpensNoWindow(t *testing.T) {
	const window = `Add-Type -Name Console -Namespace Conduit -MemberDefinition '[DllImport("kernel32.dll")] public static extern IntPtr GetConsoleWindow();'
[Conduit.Console]::GetConsoleWindow().ToInt64()`
	out, err := runHiddenPowerShell(context.Background(), window)
	if err != nil {
		t.Fatal(err)
	}
	if out != "0" {
		t.Fatalf("PowerShell has the console window %q", out)
	}
}

func TestNotificationArrives(t *testing.T) {
	const path = `Software\Classes\AppUserModelId\ConduitTest`
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, path) })
	if err := registerNotificationSender(path, "Conduit", `C:\icon.png`); err != nil {
		t.Fatal(err)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	for name, want := range map[string]string{"DisplayName": "Conduit", "IconUri": `C:\icon.png`} {
		if got, _, err := key.GetStringValue(name); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}

	const title, body = `Готово "$(whoami)"`, "<b>@bot</b> & co"
	if err := showNotification(context.Background(), "ConduitTest", title, body); err != nil {
		t.Fatal(err)
	}
	// Windows keeps what it accepted in the notification center.
	const history = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
$history = [Windows.UI.Notifications.ToastNotificationManager]::History
foreach ($toast in $history.GetHistory('ConduitTest')) { $toast.Content.GetElementsByTagName('text') | ForEach-Object { $_.InnerText } }
$history.Clear('ConduitTest')`
	out, err := runHiddenPowerShell(context.Background(), history)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.ReplaceAll(out, "\r\n", "\n"), title+"\n"+body; got != want {
		t.Fatalf("the notification center has %q, want %q", got, want)
	}
}

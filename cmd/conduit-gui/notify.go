//go:build desktop

package main

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// sendNativeDesktopNotification dispatches a native OS notification banner
// (macOS Notification Center, Linux via notify-send, Windows via PowerShell toast).
// On macOS a binary outside Conduit.app has no identity of its own, so it goes through
// osascript, and macOS shows that only if Script Editor is allowed. All user strings are passed strictly as argv parameters
// rather than interpolated into shell/script source.
func sendNativeDesktopNotification(ctx context.Context, title, subtitle, body string, playSound bool) error {
	cleanTitle := truncateNotifyText(title, 120)
	if cleanTitle == "" {
		cleanTitle = "Conduit"
	}
	cleanSub := truncateNotifyText(subtitle, 120)
	cleanBody := truncateNotifyText(body, 280)
	if cleanBody == "" {
		cleanBody = cleanTitle
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if handled, err := sendAppNotification(ctx, cleanTitle, cleanSub, cleanBody, playSound); handled {
		return err
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	switch runtime.GOOS {
	case "darwin":
		soundName := ""
		if playSound {
			soundName = "Pop"
		}
		script := `on run argv
	set msgBody to item 1 of argv
	set msgTitle to item 2 of argv
	set msgSub to item 3 of argv
	set snd to item 4 of argv
	if snd is not "" then
		display notification msgBody with title msgTitle subtitle msgSub sound name snd
	else
		display notification msgBody with title msgTitle subtitle msgSub
	end if
end run`
		cmd := exec.CommandContext(cmdCtx, "osascript", "-e", script, "--", cleanBody, cleanTitle, cleanSub, soundName)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("macos notification failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil

	case "linux":
		bin, err := exec.LookPath("notify-send")
		if err != nil {
			return fmt.Errorf("notify-send is not installed: %w", err)
		}
		fullBody := cleanBody
		if cleanSub != "" {
			fullBody = cleanSub + " — " + cleanBody
		}
		cmd := exec.CommandContext(cmdCtx, bin, "--app-name=Conduit", cleanTitle, fullBody)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("linux notification failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil

	case "windows":
		ps, err := exec.LookPath("powershell")
		if err != nil {
			return nil
		}
		// Pass title/body via environment variables to avoid script injection.
		psScript := `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null; ` +
			`$xml = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02); ` +
			`$nodes = $xml.GetElementsByTagName('text'); ` +
			`$nodes.Item(0).AppendChild($xml.CreateTextNode($env:CONDUIT_NOTIFY_TITLE)) | Out-Null; ` +
			`$nodes.Item(1).AppendChild($xml.CreateTextNode($env:CONDUIT_NOTIFY_BODY)) | Out-Null; ` +
			`$toast = [Windows.UI.Notifications.ToastNotification]::new($xml); ` +
			`[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('Conduit').Show($toast)`
		fullBody := cleanBody
		if cleanSub != "" {
			fullBody = cleanSub + " — " + cleanBody
		}
		cmd := exec.CommandContext(cmdCtx, ps, "-NoProfile", "-NonInteractive", "-Command", psScript)
		cmd.Env = append(cmd.Environ(),
			"CONDUIT_NOTIFY_TITLE="+cleanTitle,
			"CONDUIT_NOTIFY_BODY="+fullBody,
		)
		_ = cmd.Run()
		return nil

	default:
		return nil
	}
}

func truncateNotifyText(s string, maxRunes int) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	runes := []rune(cleaned)
	if len(runes) <= maxRunes {
		return cleaned
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

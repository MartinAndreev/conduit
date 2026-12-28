//go:build desktop && darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework UserNotifications
#include <stdlib.h>
#import <Foundation/Foundation.h>
#import <UserNotifications/UserNotifications.h>

// Whether macOS shows notifications from this app: 1 yes, 0 no or not asked yet, -1 no answer.
static int conduitNotificationsAllowed(void) {
	__block int allowed = -1;
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	[[UNUserNotificationCenter currentNotificationCenter]
		getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *settings) {
			allowed = settings.authorizationStatus == UNAuthorizationStatusAuthorized ||
				settings.authorizationStatus == UNAuthorizationStatusProvisional;
			dispatch_semaphore_signal(done);
		}];
	dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC));
	return allowed;
}

// Returns NULL when macOS took the notification, or the reason, which the caller frees.
// Wails can send too, but always with a sound.
static char *conduitSendNotification(const char *title, const char *subtitle, const char *body, int sound) {
	@autoreleasepool {
		UNMutableNotificationContent *content = [UNMutableNotificationContent new];
		content.title = [NSString stringWithUTF8String:title] ?: @"Conduit";
		content.subtitle = [NSString stringWithUTF8String:subtitle] ?: @"";
		content.body = [NSString stringWithUTF8String:body] ?: @"";
		if (sound) {
			content.sound = [UNNotificationSound defaultSound];
		}
		UNNotificationRequest *request =
			[UNNotificationRequest requestWithIdentifier:[[NSUUID UUID] UUIDString] content:content trigger:nil];

		__block NSString *failure = @"macOS did not answer";
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		[[UNUserNotificationCenter currentNotificationCenter]
			addNotificationRequest:request
			withCompletionHandler:^(NSError *error) {
				failure = error == nil ? nil : [error localizedDescription];
				dispatch_semaphore_signal(done);
			}];
		dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC));
		return failure == nil ? NULL : strdup([failure UTF8String]);
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var errNotificationsBlocked = errors.New("macOS blocks notifications from Conduit. Allow them in System Settings → Notifications → Conduit")

var (
	macNotificationsOnce sync.Once
	macNotificationsErr  error
)

// startMacNotifications connects the app to the notification center. It fails for a
// binary outside Conduit.app, and asking the notification center then would crash it.
func startMacNotifications(ctx context.Context) error {
	macNotificationsOnce.Do(func() {
		macNotificationsErr = runtime.InitializeNotifications(ctx)
		if macNotificationsErr != nil {
			return
		}
		runtime.OnNotificationResponse(ctx, func(runtime.NotificationResult) {
			runtime.WindowUnminimise(ctx)
			runtime.WindowShow(ctx)
		})
	})
	return macNotificationsErr
}

// allowNativeNotifications asks the user the first time. Later macOS answers by itself.
func allowNativeNotifications(ctx context.Context) error {
	if err := startMacNotifications(ctx); err != nil {
		return nil // The osascript fallback has no permission of its own to ask for.
	}
	if C.conduitNotificationsAllowed() == 1 {
		return nil
	}
	if granted, err := runtime.RequestNotificationAuthorization(ctx); err != nil {
		return fmt.Errorf("%w (%v)", errNotificationsBlocked, err)
	} else if !granted {
		return errNotificationsBlocked
	}
	return nil
}

// sendAppNotification sends as Conduit itself. handled is false outside Conduit.app.
func sendAppNotification(ctx context.Context, title, subtitle, body string, playSound bool) (handled bool, err error) {
	if err := startMacNotifications(ctx); err != nil {
		return false, nil
	}
	if err := allowNativeNotifications(ctx); err != nil {
		return true, err
	}
	cTitle, cSubtitle, cBody := C.CString(title), C.CString(subtitle), C.CString(body)
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cSubtitle))
	defer C.free(unsafe.Pointer(cBody))
	sound := C.int(0)
	if playSound {
		sound = 1
	}
	if reason := C.conduitSendNotification(cTitle, cSubtitle, cBody, sound); reason != nil {
		defer C.free(unsafe.Pointer(reason))
		return true, fmt.Errorf("macos notification failed: %s", C.GoString(reason))
	}
	return true, nil
}

//go:build desktop && !darwin

package main

import "context"

func allowNativeNotifications(context.Context) error { return nil }

func sendAppNotification(context.Context, string, string, string, bool) (bool, error) {
	return false, nil
}

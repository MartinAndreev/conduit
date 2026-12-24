//go:build desktop && darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>
#include <string.h>

static char* pickConduitDirectoryPath(void) {
	__block char *result = NULL;
	void (^work)(void) = ^{
		@autoreleasepool {
			NSOpenPanel *panel = [NSOpenPanel openPanel];
			[panel setTitle:@"Select Project Folder"];
			[panel setPrompt:@"Choose"];
			[panel setCanChooseFiles:NO];
			[panel setCanChooseDirectories:YES];
			[panel setCanCreateDirectories:YES];
			[panel setAllowsMultipleSelection:NO];
			[[NSApplication sharedApplication] activateIgnoringOtherApps:YES];
			NSModalResponse resp = [panel runModal];
			if (resp != NSModalResponseOK) {
				return;
			}
			NSURL *url = [[panel URLs] firstObject];
			if (url == nil) {
				return;
			}
			NSString *path = [url path];
			if (path == nil || [path length] == 0) {
				return;
			}
			const char *utf8 = [path UTF8String];
			if (utf8 != NULL) {
				result = strdup(utf8);
			}
		}
	};
	if ([NSThread isMainThread]) {
		work();
	} else {
		dispatch_sync(dispatch_get_main_queue(), work);
	}
	return result;
}
*/
import "C"
import (
	"context"
	"unsafe"
)

func pickNativeDirectory(_ context.Context) (string, error) {
	cstr := C.pickConduitDirectoryPath()
	if cstr == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(cstr))
	return C.GoString(cstr), nil
}

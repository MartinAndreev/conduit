//go:build desktop && darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

static void setConduitDockIcon(const void *bytes, int length) {
	if (bytes == NULL || length <= 0) {
		return;
	}
	@autoreleasepool {
		NSData *data = [NSData dataWithBytes:bytes length:(NSUInteger)length];
		NSImage *img = [[NSImage alloc] initWithData:data];
		dispatch_async(dispatch_get_main_queue(), ^{
			if (img != nil) {
				[[NSApplication sharedApplication] setApplicationIconImage:img];
			}
			NSMenu *mainMenu = [[NSApplication sharedApplication] mainMenu];
			if (mainMenu != nil && [mainMenu numberOfItems] > 0) {
				NSMenuItem *appItem = [mainMenu itemAtIndex:0];
				if (appItem != nil) {
					[appItem setTitle:@"Conduit"];
					if ([appItem submenu] != nil) {
						[[appItem submenu] setTitle:@"Conduit"];
					}
				}
			}
		});
	}
}
*/
import "C"
import "unsafe"

func applyDockIcon(pngBytes []byte) {
	if len(pngBytes) == 0 {
		return
	}
	C.setConduitDockIcon(unsafe.Pointer(&pngBytes[0]), C.int(len(pngBytes)))
}

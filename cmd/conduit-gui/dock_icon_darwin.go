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
		if (img != nil) {
			dispatch_async(dispatch_get_main_queue(), ^{
				[[NSApplication sharedApplication] setApplicationIconImage:img];
			});
		}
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

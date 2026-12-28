//go:build desktop && darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework UniformTypeIdentifiers
#import <Cocoa/Cocoa.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include <stdlib.h>
#include <string.h>

static char* pickConduitAvatarDataURL(void) {
	__block char *result = NULL;
	void (^work)(void) = ^{
		@autoreleasepool {
			NSOpenPanel *panel = [NSOpenPanel openPanel];
			[panel setTitle:@"Select Bot Photo"];
			[panel setPrompt:@"Choose"];
			[panel setCanChooseFiles:YES];
			[panel setCanChooseDirectories:NO];
			[panel setAllowsMultipleSelection:NO];
			if (@available(macOS 11.0, *)) {
				[panel setAllowedContentTypes:@[UTTypeImage]];
			}
			[[NSApplication sharedApplication] activateIgnoringOtherApps:YES];
			NSModalResponse resp = [panel runModal];
			if (resp != NSModalResponseOK) {
				return;
			}
			NSURL *url = [[panel URLs] firstObject];
			if (url == nil) {
				return;
			}
			NSImage *src = [[NSImage alloc] initWithContentsOfURL:url];
			if (src == nil || src.size.width <= 0 || src.size.height <= 0) {
				return;
			}

			const NSInteger targetSize = 160;
			NSBitmapImageRep *rep = [[NSBitmapImageRep alloc]
				initWithBitmapDataPlanes:NULL
				pixelsWide:targetSize
				pixelsHigh:targetSize
				bitsPerSample:8
				samplesPerPixel:4
				hasAlpha:YES
				isPlanar:NO
				colorSpaceName:NSCalibratedRGBColorSpace
				bytesPerRow:0
				bitsPerPixel:0];
			if (rep == nil) {
				return;
			}
			[NSGraphicsContext saveGraphicsState];
			NSGraphicsContext *gctx = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
			[NSGraphicsContext setCurrentContext:gctx];
			[gctx setImageInterpolation:NSImageInterpolationHigh];

			CGFloat sw = src.size.width;
			CGFloat sh = src.size.height;
			CGFloat scale = MAX((CGFloat)targetSize / sw, (CGFloat)targetSize / sh);
			CGFloat dw = sw * scale;
			CGFloat dh = sh * scale;
			NSRect dstRect = NSMakeRect(((CGFloat)targetSize - dw) / 2.0, ((CGFloat)targetSize - dh) / 2.0, dw, dh);
			[src drawInRect:dstRect fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1.0];
			[NSGraphicsContext restoreGraphicsState];

			NSString *mime = @"image/png";
			NSData *encoded = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
			// Keep encoded payload compact (<32 KiB raw -> <44 KiB base64); switch to JPEG for photos.
			if (encoded == nil || encoded.length > 32768) {
				mime = @"image/jpeg";
				encoded = [rep representationUsingType:NSBitmapImageFileTypeJPEG
					properties:@{NSImageCompressionFactor: @(0.84)}];
			}
			if (encoded == nil || encoded.length == 0) {
				return;
			}
			NSString *b64 = [encoded base64EncodedStringWithOptions:0];
			NSString *dataURL = [NSString stringWithFormat:@"data:%@;base64,%@", mime, b64];
			const char *utf8 = [dataURL UTF8String];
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

func pickNativeImageDataURL(_ context.Context) (string, error) {
	cstr := C.pickConduitAvatarDataURL()
	if cstr == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(cstr))
	return C.GoString(cstr), nil
}

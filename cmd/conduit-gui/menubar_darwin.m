//go:build desktop && darwin

#import <Cocoa/Cocoa.h>
#import "menubar_darwin.h"

@interface ConduitMenuBarTarget : NSObject
- (void)clicked:(NSMenuItem *)item;
@end

@implementation ConduitMenuBarTarget
- (void)clicked:(NSMenuItem *)item {
	goMenuBarClicked((int)item.tag);
}
@end

static NSStatusItem *statusItem;
static ConduitMenuBarTarget *target;

// The logo without its colours. The coordinates are the ones of icon.svg, and macOS
// colours a template image for the menu bar.
static NSImage *logo(void) {
	const CGFloat points = 18, from = 20, size = 88;
	NSImage *image = [NSImage imageWithSize:NSMakeSize(points, points)
	                                flipped:YES
	                         drawingHandler:^BOOL(NSRect rect) {
		NSAffineTransform *scale = [NSAffineTransform transform];
		[scale scaleBy:points / size];
		[scale translateXBy:-from yBy:-from];
		[scale concat];
		[[NSColor blackColor] set];
		const NSPoint center = NSMakePoint(64, 64);
		const CGFloat arcs[2][2] = {{198, 323}, {18, 143}};
		for (int i = 0; i < 2; i++) {
			NSBezierPath *arc = [NSBezierPath bezierPath];
			[arc appendBezierPathWithArcWithCenter:center radius:35 startAngle:arcs[i][0] endAngle:arcs[i][1]];
			arc.lineWidth = 10;
			arc.lineCapStyle = NSLineCapStyleRound;
			[arc stroke];
		}
		[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(50, 50, 28, 28)] fill];
		return YES;
	}];
	image.template = YES;
	image.accessibilityDescription = @"Conduit";
	return image;
}

static void onMenu(void (^change)(NSMenu *menu)) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (statusItem == nil) {
			target = [ConduitMenuBarTarget new];
			statusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength];
			statusItem.button.image = logo();
			statusItem.button.toolTip = @"Conduit";
			statusItem.menu = [NSMenu new];
		}
		change(statusItem.menu);
	});
}

void conduitMenuBarClear(void) {
	onMenu(^(NSMenu *menu) {
		[menu removeAllItems];
	});
}

void conduitMenuBarAddSeparator(void) {
	onMenu(^(NSMenu *menu) {
		[menu addItem:[NSMenuItem separatorItem]];
	});
}

void conduitMenuBarAddItem(int action, const char *title) {
	NSString *text = [NSString stringWithUTF8String:title] ?: @"";
	onMenu(^(NSMenu *menu) {
		NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:text action:@selector(clicked:) keyEquivalent:@""];
		item.target = target;
		item.tag = action;
		[menu addItem:item];
	});
}

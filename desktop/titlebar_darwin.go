//go:build darwin

package main

/*
#cgo darwin CFLAGS: -x objective-c -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

static void weftApplyCompactTitlebar(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSAppearance *dark = nil;
		if (@available(macOS 10.14, *)) {
			dark = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
		}
		for (NSWindow *win in [NSApp windows]) {
			if (dark != nil) {
				[win setAppearance:dark];
			}
			if (@available(macOS 11.0, *)) {
				if ([win toolbar] != nil) {
					[win setToolbarStyle:NSWindowToolbarStyleUnifiedCompact];
				}
			}
		}
	});
}
*/
import "C"

func configurePlatformTitlebar() {
	C.weftApplyCompactTitlebar()
}

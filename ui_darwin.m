#import <Cocoa/Cocoa.h>
#include "_cgo_export.h"

@interface Delegate : NSObject <NSApplicationDelegate>
@end

@implementation Delegate
- (void)applicationDidFinishLaunching:(NSNotification *)n { goOpenPage(); }
- (BOOL)applicationShouldHandleReopen:(NSApplication *)a hasVisibleWindows:(BOOL)v {
  goOpenPage();
  return NO;
}
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)a {
  goFinish();
  return NSTerminateNow;
}
- (void)showPage:(id)sender { goOpenPage(); }
@end

void runApp(void) {
  @autoreleasepool {
    NSApplication *app = [NSApplication sharedApplication];
    static Delegate *d; // the app does not keep its delegate alive
    d = [Delegate new];
    app.delegate = d;
    [app setActivationPolicy:NSApplicationActivationPolicyRegular];
    NSMenu *bar = [NSMenu new], *menu = [NSMenu new];
    NSMenuItem *item = [NSMenuItem new];
    [bar addItem:item];
    item.submenu = menu;
    NSMenuItem *show = [menu addItemWithTitle:@"Show Command Center" action:@selector(showPage:) keyEquivalent:@"o"];
    show.target = d;
    [menu addItem:[NSMenuItem separatorItem]];
    [menu addItemWithTitle:@"Quit Callback Command Center" action:@selector(terminate:) keyEquivalent:@"q"];
    app.mainMenu = bar;
    [app run];
  }
}

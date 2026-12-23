//go:build desktop && darwin

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <stdlib.h>
#import <string.h>
#import "native_webview_darwin.h"

static NSString *const kConduitTelemetryScript =
    @"(function(){"
    @"if(window.__conduitBridgeInstalled)return;window.__conduitBridgeInstalled=true;"
    @"const post=(obj)=>{try{window.webkit.messageHandlers.conduitBrowser.postMessage(JSON.stringify(obj));}catch(e){}};"
    @"['log','info','warn','error','debug'].forEach((lvl)=>{"
    @"  const orig=console[lvl];"
    @"  console[lvl]=function(...args){"
    @"    try{const text=args.map(a=>{if(typeof a==='string')return a;try{return JSON.stringify(a);}catch{return String(a);}}).join(' ');"
    @"    post({kind:'console',level:lvl==='warn'?'warning':lvl,text:text.slice(0,2048)});}catch(e){}"
    @"    return orig.apply(console,args);"
    @"  };"
    @"});"
    @"const origFetch=window.fetch;"
    @"if(origFetch){window.fetch=function(input,init){"
    @"  const url=typeof input==='string'?input:(input&&input.url?input.url:String(input));"
    @"  const method=(init&&init.method)||(input&&input.method)||'GET';"
    @"  return origFetch.apply(this,arguments).then(res=>{"
    @"    post({kind:'network',method:String(method).toUpperCase(),url:String(url),status:res.status});"
    @"    return res;"
    @"  }).catch(err=>{"
    @"    post({kind:'network',method:String(method).toUpperCase(),url:String(url),failed:true,error:String(err)});"
    @"    throw err;"
    @"  });"
    @"};}"
    @"})();";

static char *dupCString(NSString *s) {
    if (s == nil) {
        return strdup("");
    }
    const char *utf8 = [s UTF8String];
    if (utf8 == NULL) {
        return strdup("");
    }
    return strdup(utf8);
}

@interface ConduitWebViewTab : NSObject <WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler>
@property (nonatomic, copy) NSString *tabID;
@property (nonatomic, strong) WKWebView *webView;
@end

@implementation ConduitWebViewTab

- (void)emitState {
    WKWebView *wv = self.webView;
    if (wv == nil) return;
    char *tid = dupCString(self.tabID);
    char *title = dupCString(wv.title.length > 0 ? wv.title : (wv.URL.absoluteString ?: @"New Tab"));
    char *url = dupCString(wv.URL.absoluteString ?: @"about:blank");
    int loading = wv.isLoading ? 1 : 0;
    int canBack = wv.canGoBack ? 1 : 0;
    int canFwd = wv.canGoForward ? 1 : 0;
    goNativeWebViewStateChanged(tid, title, url, loading, canBack, canFwd);
    free(tid);
    free(title);
    free(url);
}

- (void)observeValueForKeyPath:(NSString *)keyPath
                      ofObject:(id)object
                        change:(NSDictionary<NSKeyValueChangeKey,id> *)change
                       context:(void *)context {
    [self emitState];
}

- (void)webView:(WKWebView *)webView didStartProvisionalNavigation:(WKNavigation *)navigation {
    [self emitState];
}

- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
    [self emitState];
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    [self emitState];
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    [self emitState];
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    [self emitState];
}

- (WKWebView *)webView:(WKWebView *)webView
    createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
               forNavigationAction:(WKNavigationAction *)navigationAction
                    windowFeatures:(WKWindowFeatures *)windowFeatures {
    NSURL *targetURL = navigationAction.request.URL;
    if (targetURL != nil && targetURL.absoluteString.length > 0) {
        char *u = dupCString(targetURL.absoluteString);
        goNativeWebViewNewTabRequest(u);
        free(u);
    }
    return nil;
}

- (void)userContentController:(WKUserContentController *)userContentController
      didReceiveScriptMessage:(WKScriptMessage *)message {
    if (![message.body isKindOfClass:[NSString class]]) return;
    char *tid = dupCString(self.tabID);
    char *payload = dupCString((NSString *)message.body);
    goNativeWebViewLogMessage(tid, payload);
    free(tid);
    free(payload);
}

@end

static NSMutableDictionary<NSString *, ConduitWebViewTab *> *gConduitTabs = nil;

static NSMutableDictionary<NSString *, ConduitWebViewTab *> *tabsMap(void) {
    if (gConduitTabs == nil) {
        gConduitTabs = [[NSMutableDictionary alloc] init];
    }
    return gConduitTabs;
}

static NSView *findHostContentView(void) {
    NSWindow *win = [NSApp mainWindow];
    if (win == nil) {
        win = [NSApp keyWindow];
    }
    if (win == nil) {
        NSArray<NSWindow *> *wins = [NSApp windows];
        for (NSWindow *w in wins) {
            if (w.contentView != nil) {
                win = w;
                break;
            }
        }
    }
    return win ? win.contentView : nil;
}

static void destroyTabObject(ConduitWebViewTab *tab) {
    if (tab == nil) return;
    WKWebView *wv = tab.webView;
    if (wv != nil) {
        @try {
            [wv removeObserver:tab forKeyPath:@"title"];
            [wv removeObserver:tab forKeyPath:@"URL"];
            [wv removeObserver:tab forKeyPath:@"loading"];
            [wv removeObserver:tab forKeyPath:@"canGoBack"];
            [wv removeObserver:tab forKeyPath:@"canGoForward"];
        } @catch (NSException *ignored) {}
        [wv.configuration.userContentController removeScriptMessageHandlerForName:@"conduitBrowser"];
        wv.navigationDelegate = nil;
        wv.UIDelegate = nil;
        [wv stopLoading];
        [wv removeFromSuperview];
        tab.webView = nil;
    }
}

void conduitWebViewOpenTab(const char *tabID, const char *urlStr) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    NSString *urlText = urlStr ? [NSString stringWithUTF8String:urlStr] : @"about:blank";
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSMutableDictionary *map = tabsMap();
            ConduitWebViewTab *existing = map[tid];
            if (existing != nil) {
                if (urlText.length > 0 && ![urlText isEqualToString:@"about:blank"]) {
                    NSURL *u = [NSURL URLWithString:urlText];
                    if (u != nil) {
                        [existing.webView loadRequest:[NSURLRequest requestWithURL:u]];
                    }
                }
                [existing emitState];
                return;
            }

            NSView *hostView = findHostContentView();
            if (hostView == nil) return;

            ConduitWebViewTab *tab = [[ConduitWebViewTab alloc] init];
            tab.tabID = tid;

            WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
            cfg.websiteDataStore = [WKWebsiteDataStore defaultDataStore];
            @try {
                [cfg.preferences setValue:@YES forKey:@"developerExtrasEnabled"];
            } @catch (NSException *ignored) {}

            WKUserContentController *ucc = [[WKUserContentController alloc] init];
            WKUserScript *script = [[WKUserScript alloc] initWithSource:kConduitTelemetryScript
                                                          injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                                       forMainFrameOnly:YES];
            [ucc addUserScript:script];
            [ucc addScriptMessageHandler:tab name:@"conduitBrowser"];
            cfg.userContentController = ucc;

            WKWebView *wv = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 800, 600) configuration:cfg];
            wv.navigationDelegate = tab;
            wv.UIDelegate = tab;
            wv.hidden = YES;
            wv.allowsBackForwardNavigationGestures = YES;
            wv.allowsMagnification = YES;
            if (@available(macOS 13.3, *)) {
                wv.inspectable = YES;
            }

            [wv addObserver:tab forKeyPath:@"title" options:NSKeyValueObservingOptionNew context:NULL];
            [wv addObserver:tab forKeyPath:@"URL" options:NSKeyValueObservingOptionNew context:NULL];
            [wv addObserver:tab forKeyPath:@"loading" options:NSKeyValueObservingOptionNew context:NULL];
            [wv addObserver:tab forKeyPath:@"canGoBack" options:NSKeyValueObservingOptionNew context:NULL];
            [wv addObserver:tab forKeyPath:@"canGoForward" options:NSKeyValueObservingOptionNew context:NULL];

            tab.webView = wv;
            map[tid] = tab;
            [hostView addSubview:wv positioned:NSWindowAbove relativeTo:nil];

            if (urlText.length > 0 && ![urlText isEqualToString:@"about:blank"]) {
                NSURL *u = [NSURL URLWithString:urlText];
                if (u != nil) {
                    [wv loadRequest:[NSURLRequest requestWithURL:u]];
                }
            }
            [tab emitState];
        }
    });
}

void conduitWebViewSetBounds(const char *tabID, double x, double y, double w, double h, bool visible) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSMutableDictionary *map = tabsMap();
            NSView *hostView = findHostContentView();
            if (hostView == nil) return;
            NSRect hostBounds = hostView.bounds;
            BOOL flipped = hostView.isFlipped;

            for (NSString *key in map) {
                ConduitWebViewTab *tab = map[key];
                if (tab.webView == nil) continue;
                if ([key isEqualToString:tid] && visible && w >= 40 && h >= 40) {
                    CGFloat nsY = flipped ? y : (hostBounds.size.height - y - h);
                    NSRect target = NSMakeRect(x, nsY, w, h);
                    if (!NSEqualRects(tab.webView.frame, target)) {
                        [tab.webView setFrame:target];
                    }
                    if (tab.webView.hidden) {
                        tab.webView.hidden = NO;
                    }
                } else if (!tab.webView.hidden) {
                    tab.webView.hidden = YES;
                }
            }
        }
    });
}

void conduitWebViewHideAll(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSMutableDictionary *map = tabsMap();
            for (NSString *key in map) {
                ConduitWebViewTab *tab = map[key];
                if (tab.webView != nil && !tab.webView.hidden) {
                    tab.webView.hidden = YES;
                }
            }
        }
    });
}

void conduitWebViewNavigate(const char *tabID, const char *urlStr) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    NSString *urlText = urlStr ? [NSString stringWithUTF8String:urlStr] : @"about:blank";
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            ConduitWebViewTab *tab = tabsMap()[tid];
            if (tab == nil || tab.webView == nil) return;
            NSURL *u = [NSURL URLWithString:urlText];
            if (u != nil) {
                [tab.webView loadRequest:[NSURLRequest requestWithURL:u]];
            }
        }
    });
}

void conduitWebViewBack(const char *tabID) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        ConduitWebViewTab *tab = tabsMap()[tid];
        if (tab.webView.canGoBack) {
            [tab.webView goBack];
        }
    });
}

void conduitWebViewForward(const char *tabID) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        ConduitWebViewTab *tab = tabsMap()[tid];
        if (tab.webView.canGoForward) {
            [tab.webView goForward];
        }
    });
}

void conduitWebViewReload(const char *tabID) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        ConduitWebViewTab *tab = tabsMap()[tid];
        [tab.webView reload];
    });
}

void conduitWebViewCloseTab(const char *tabID) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSMutableDictionary *map = tabsMap();
            ConduitWebViewTab *tab = map[tid];
            if (tab != nil) {
                destroyTabObject(tab);
                [map removeObjectForKey:tid];
            }
        }
    });
}

void conduitWebViewCloseAll(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSMutableDictionary *map = tabsMap();
            for (NSString *key in [map allKeys]) {
                destroyTabObject(map[key]);
            }
            [map removeAllObjects];
        }
    });
}

void conduitWebViewClearData(const char *tabID) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            ConduitWebViewTab *tab = tabsMap()[tid];
            __weak ConduitWebViewTab *weakTab = tab;
            WKWebsiteDataStore *store = tab.webView ? tab.webView.configuration.websiteDataStore : [WKWebsiteDataStore defaultDataStore];
            NSSet<NSString *> *types = [WKWebsiteDataStore allWebsiteDataTypes];
            [store removeDataOfTypes:types modifiedSince:[NSDate dateWithTimeIntervalSince1970:0] completionHandler:^{
                ConduitWebViewTab *strongTab = weakTab;
                if (strongTab != nil && strongTab.webView != nil) {
                    [strongTab.webView reload];
                }
            }];
        }
    });
}

void conduitWebViewTakeScreenshot(const char *tabID, long long reqID) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            ConduitWebViewTab *tab = tabsMap()[tid];
            if (tab == nil || tab.webView == nil) {
                char *err = strdup("native tab not found");
                goNativeWebViewScreenshotDone(reqID, NULL, err);
                free(err);
                return;
            }
            WKSnapshotConfiguration *cfg = [[WKSnapshotConfiguration alloc] init];
            [tab.webView takeSnapshotWithConfiguration:cfg completionHandler:^(NSImage *snapshotImage, NSError *error) {
                if (error != nil || snapshotImage == nil) {
                    char *err = dupCString(error ? error.localizedDescription : @"snapshot failed");
                    goNativeWebViewScreenshotDone(reqID, NULL, err);
                    free(err);
                    return;
                }
                NSData *tiffData = [snapshotImage TIFFRepresentation];
                NSBitmapImageRep *rep = tiffData ? [NSBitmapImageRep imageRepWithData:tiffData] : nil;
                NSData *pngData = rep ? [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}] : nil;
                if (pngData == nil) {
                    char *err = strdup("failed to encode PNG snapshot");
                    goNativeWebViewScreenshotDone(reqID, NULL, err);
                    free(err);
                    return;
                }
                NSString *b64 = [pngData base64EncodedStringWithOptions:0];
                char *out = dupCString(b64);
                goNativeWebViewScreenshotDone(reqID, out, NULL);
                free(out);
            }];
        }
    });
}

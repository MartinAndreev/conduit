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
    @"const headersToObj=(h)=>{const out={};if(!h)return out;try{if(typeof h.forEach==='function'){h.forEach((v,k)=>{out[String(k)]=String(v).slice(0,300);});}else if(Array.isArray(h)){h.forEach(([k,v])=>{out[String(k)]=String(v).slice(0,300);});}else if(typeof h==='object'){Object.keys(h).forEach(k=>{out[String(k)]=String(h[k]).slice(0,300);});}}catch(e){}return out;};"
    @"const origFetch=window.fetch;"
    @"if(origFetch){window.fetch=function(input,init){"
    @"  const t0=performance.now();"
    @"  const url=typeof input==='string'?input:(input&&input.url?input.url:String(input));"
    @"  const method=String((init&&init.method)||(input&&input.method)||'GET').toUpperCase();"
    @"  const reqHeaders=headersToObj((init&&init.headers)||(input&&input.headers));"
    @"  return origFetch.apply(this,arguments).then(res=>{"
    @"    const respHeaders=headersToObj(res&&res.headers);"
    @"    const headers={};Object.keys(reqHeaders).forEach(k=>headers['req:'+k]=reqHeaders[k]);Object.keys(respHeaders).forEach(k=>headers['resp:'+k]=respHeaders[k]);"
    @"    post({kind:'network',resource_type:'fetch',method,url:String(url),status:res.status,status_text:res.statusText||'',mime_type:respHeaders['content-type']||'',duration_ms:Math.round(performance.now()-t0),headers});"
    @"    return res;"
    @"  }).catch(err=>{"
    @"    post({kind:'network',resource_type:'fetch',method,url:String(url),failed:true,error:String(err),duration_ms:Math.round(performance.now()-t0),headers:reqHeaders});"
    @"    throw err;"
    @"  });"
    @"};}"
    @"if(window.XMLHttpRequest){"
    @"  const origOpen=XMLHttpRequest.prototype.open;"
    @"  const origSend=XMLHttpRequest.prototype.send;"
    @"  const origSetHeader=XMLHttpRequest.prototype.setRequestHeader;"
    @"  XMLHttpRequest.prototype.open=function(method,url){this.__cnd={method:String(method||'GET').toUpperCase(),url:String(url||''),headers:{}};"
    @"    return origOpen.apply(this,arguments);};"
    @"  XMLHttpRequest.prototype.setRequestHeader=function(k,v){if(this.__cnd)this.__cnd.headers['req:'+String(k)]=String(v).slice(0,300);return origSetHeader.apply(this,arguments);};"
    @"  XMLHttpRequest.prototype.send=function(){"
    @"    const meta=this.__cnd;const t0=performance.now();"
    @"    if(meta){this.addEventListener('loadend',()=>{"
    @"      const headers=Object.assign({},meta.headers);"
    @"      try{const raw=this.getAllResponseHeaders()||'';raw.trim().split(/[\\r\\n]+/).forEach(line=>{const idx=line.indexOf(':');if(idx>0){headers['resp:'+line.slice(0,idx).trim()]=line.slice(idx+1).trim().slice(0,300);}});}catch(e){}"
    @"      post({kind:'network',resource_type:'xhr',method:meta.method,url:this.responseURL||meta.url,status:this.status||0,status_text:this.statusText||'',mime_type:headers['resp:content-type']||'',failed:this.status===0,duration_ms:Math.round(performance.now()-t0),headers});"
    @"    });}"
    @"    return origSend.apply(this,arguments);"
    @"  };"
    @"}"
    @"try{const seenRes=new Set();const emitRes=(entry)=>{"
    @"  if(!entry||!entry.name||entry.initiatorType==='fetch'||entry.initiatorType==='xmlhttprequest')return;"
    @"  const key=entry.name+'@'+Math.round(entry.startTime);if(seenRes.has(key))return;seenRes.add(key);"
    @"  post({kind:'network',resource_type:entry.initiatorType||'resource',method:'GET',url:entry.name,status:entry.responseStatus||200,duration_ms:Math.round(entry.duration||0)});"
    @"};"
    @"if(typeof PerformanceObserver!=='undefined'){new PerformanceObserver((list)=>{list.getEntries().forEach(emitRes);}).observe({type:'resource',buffered:true});}"
    @"}catch(e){}"
    @"})();";

static NSString *const kConduitAnnotatePickerJS =
    @"(function(enable){"
    @"const ID='__conduit_annotate_overlay__';"
    @"const BADGE_ID='__conduit_annotate_badge__';"
    @"const DRAG_ID='__conduit_annotate_drag__';"
    @"const cleanup=()=>{"
    @"  const st=window.__conduitAnnotateState;if(!st)return;"
    @"  window.removeEventListener('pointermove',st.onMove,true);"
    @"  window.removeEventListener('pointerdown',st.onDown,true);"
    @"  window.removeEventListener('pointerup',st.onUp,true);"
    @"  window.removeEventListener('mousedown',st.onBlock,true);"
    @"  window.removeEventListener('mouseup',st.onBlock,true);"
    @"  window.removeEventListener('click',st.onBlock,true);"
    @"  window.removeEventListener('dragstart',st.onBlock,true);"
    @"  window.removeEventListener('keydown',st.onKey,true);"
    @"  if(st.box)st.box.remove();if(st.badge)st.badge.remove();if(st.dragBox)st.dragBox.remove();"
    @"  document.documentElement.style.cursor=st.prevCursor||'';"
    @"  document.documentElement.style.webkitUserSelect=st.prevSelect||'';"
    @"  document.documentElement.style.userSelect=st.prevSelect||'';"
    @"  window.__conduitAnnotateState=null;"
    @"};"
    @"if(!enable){cleanup();return;}"
    @"cleanup();"
    @"const cssEsc=(s)=>(window.CSS&&CSS.escape)?CSS.escape(s):String(s).replace(/([^a-zA-Z0-9_-])/g,'\\\\$1');"
    @"const segFor=(node)=>{"
    @"  const tag=(node.tagName||'').toLowerCase();"
    @"  if(node.id)return '#'+cssEsc(node.id);"
    @"  const tidAttr=node.getAttribute?(node.getAttribute('data-testid')?'data-testid':(node.getAttribute('data-test-id')?'data-test-id':'')):'';"
    @"  if(tidAttr){const tid=node.getAttribute(tidAttr);return tag+'['+tidAttr+'=\"'+tid.replace(/\\\\/g,'\\\\\\\\').replace(/\"/g,'\\\\\"')+'\"]';}"
    @"  let s=tag;"
    @"  if(typeof node.className==='string'&&node.className.trim()){const cls=node.className.trim().split(/\\s+/).filter(Boolean).slice(0,2);if(cls.length)s+='.'+cls.map(cssEsc).join('.');}"
    @"  const p=node.parentElement;if(p){const sibs=Array.from(p.children).filter(c=>c.tagName===node.tagName);if(sibs.length>1)s+=':nth-of-type('+(sibs.indexOf(node)+1)+')';}"
    @"  return s;"
    @"};"
    @"const buildSel=(el)=>{const parts=[];let cur=el;while(cur&&cur.nodeType===1&&parts.length<6){const seg=segFor(cur);parts.unshift(seg);if(seg.startsWith('#')||seg.includes('data-testid')||seg.includes('data-test-id'))break;cur=cur.parentElement;}return parts.join(' > ');};"
    @"const box=document.createElement('div');box.id=ID;"
    @"box.style.cssText='position:fixed;pointer-events:none;z-index:2147483645;border:2px solid #8b52f5;background:rgba(139,82,245,0.14);border-radius:4px;box-shadow:0 0 0 1px rgba(255,255,255,0.25);transition:all 40ms ease;display:none;';"
    @"const dragBox=document.createElement('div');dragBox.id=DRAG_ID;"
    @"dragBox.style.cssText='position:fixed;pointer-events:none;z-index:2147483646;border:2px dashed #8b52f5;background:rgba(139,82,245,0.16);border-radius:4px;box-shadow:0 0 0 9999px rgba(10,12,18,0.28);display:none;';"
    @"const badge=document.createElement('div');badge.id=BADGE_ID;"
    @"badge.style.cssText='position:fixed;pointer-events:none;z-index:2147483647;background:#161b24;color:#e9d5ff;border:1px solid #8b52f5;border-radius:5px;padding:2px 7px;font:600 11px/1.4 ui-monospace,SFMono-Regular,Menlo,monospace;box-shadow:0 6px 20px rgba(0,0,0,0.45);display:none;max-width:360px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;';"
    @"document.documentElement.appendChild(box);document.documentElement.appendChild(dragBox);document.documentElement.appendChild(badge);"
    @"const prevCursor=document.documentElement.style.cursor;const prevSelect=document.documentElement.style.userSelect;"
    @"document.documentElement.style.cursor='crosshair';document.documentElement.style.webkitUserSelect='none';document.documentElement.style.userSelect='none';"
    @"let hovered=null;let dragStart=null;let dragging=false;"
    @"const onMove=(e)=>{"
    @"  if(dragStart){"
    @"    e.preventDefault();e.stopPropagation();"
    @"    const cx=Math.max(0,Math.min(window.innerWidth,e.clientX));const cy=Math.max(0,Math.min(window.innerHeight,e.clientY));"
    @"    const dx=cx-dragStart.x;const dy=cy-dragStart.y;"
    @"    if(Math.hypot(dx,dy)>=8){dragging=true;}"
    @"    if(dragging){"
    @"      box.style.display='none';"
    @"      const rx=Math.min(dragStart.x,cx);const ry=Math.min(dragStart.y,cy);"
    @"      const rw=Math.abs(dx);const rh=Math.abs(dy);"
    @"      dragBox.style.display='block';dragBox.style.left=rx+'px';dragBox.style.top=ry+'px';dragBox.style.width=rw+'px';dragBox.style.height=rh+'px';"
    @"      badge.style.display='block';badge.style.borderColor='#a78bfa';badge.textContent='Region · '+Math.round(rw)+'×'+Math.round(rh);"
    @"      badge.style.left=Math.max(6,Math.min(rx,window.innerWidth-200))+'px';"
    @"      badge.style.top=(ry>28?ry-26:ry+rh+6)+'px';"
    @"    }"
    @"    return;"
    @"  }"
    @"  const el=document.elementFromPoint(e.clientX,e.clientY);"
    @"  if(!el||el===box||el===badge||el===dragBox)return;hovered=el;"
    @"  const r=el.getBoundingClientRect();"
    @"  box.style.display='block';box.style.left=r.left+'px';box.style.top=r.top+'px';box.style.width=r.width+'px';box.style.height=r.height+'px';"
    @"  badge.style.display='block';badge.style.borderColor='#8b52f5';badge.textContent=buildSel(el)+' · '+Math.round(r.width)+'×'+Math.round(r.height);"
    @"  badge.style.left=Math.max(6,Math.min(r.left,window.innerWidth-260))+'px';"
    @"  badge.style.top=(r.top>28?r.top-26:r.bottom+6)+'px';"
    @"};"
    @"const onBlock=(e)=>{e.preventDefault();e.stopPropagation();};"
    @"const onDown=(e)=>{if(e.button!==0)return;e.preventDefault();e.stopPropagation();dragStart={x:e.clientX,y:e.clientY};dragging=false;};"
    @"const onUp=(e)=>{"
    @"  if(!dragStart)return;"
    @"  e.preventDefault();e.stopPropagation();"
    @"  const start=dragStart;const wasDrag=dragging;dragStart=null;dragging=false;"
    @"  if(wasDrag){"
    @"    const cx=Math.max(0,Math.min(window.innerWidth,e.clientX));const cy=Math.max(0,Math.min(window.innerHeight,e.clientY));"
    @"    const rx=Math.min(start.x,cx);const ry=Math.min(start.y,cy);"
    @"    const rw=Math.abs(cx-start.x);const rh=Math.abs(cy-start.y);"
    @"    const vw=Math.max(1,window.innerWidth);const vh=Math.max(1,window.innerHeight);"
    @"    cleanup();"
    @"    if(rw<8||rh<8)return;"
    @"    const payload={kind:'region_picked',url:location.href,title:document.title||'',rect:{x:rx,y:ry,width:rw,height:rh},crop_rect:{x:rx/vw,y:ry/vh,width:Math.min(1,rw/vw),height:Math.min(1,rh/vh)},viewport_width:vw,viewport_height:vh};"
    @"    requestAnimationFrame(()=>requestAnimationFrame(()=>{try{window.webkit.messageHandlers.conduitBrowser.postMessage(JSON.stringify(payload));}catch(err){}}));"
    @"    return;"
    @"  }"
    @"  const el=hovered||document.elementFromPoint(e.clientX,e.clientY);"
    @"  cleanup();"
    @"  if(!el)return;"
    @"  const r=el.getBoundingClientRect();const cs=window.getComputedStyle(el);const sel=buildSel(el);"
    @"  const payload={kind:'element_picked',url:location.href,title:document.title||'',tag_name:(el.tagName||'').toLowerCase(),selector:sel,dom_path:sel,html_snippet:(el.outerHTML||'').replace(/\\s+/g,' ').slice(0,420),computed_styles:{display:cs.display,position:cs.position,color:cs.color,backgroundColor:cs.backgroundColor,fontSize:cs.fontSize,fontFamily:(cs.fontFamily||'').split(',')[0].trim(),padding:cs.padding,margin:cs.margin},rect:{x:r.left,y:r.top,width:r.width,height:r.height},pin_x:e.clientX,pin_y:e.clientY,viewport_width:window.innerWidth,viewport_height:window.innerHeight};"
    @"  requestAnimationFrame(()=>requestAnimationFrame(()=>{try{window.webkit.messageHandlers.conduitBrowser.postMessage(JSON.stringify(payload));}catch(err){}}));"
    @"};"
    @"const onKey=(e)=>{if(e.key==='Escape'){e.preventDefault();e.stopPropagation();cleanup();try{window.webkit.messageHandlers.conduitBrowser.postMessage(JSON.stringify({kind:'annotate_cancelled'}));}catch(err){}}};"
    @"window.addEventListener('pointermove',onMove,true);window.addEventListener('pointerdown',onDown,true);window.addEventListener('pointerup',onUp,true);window.addEventListener('mousedown',onBlock,true);window.addEventListener('mouseup',onBlock,true);window.addEventListener('click',onBlock,true);window.addEventListener('dragstart',onBlock,true);window.addEventListener('keydown',onKey,true);"
    @"window.__conduitAnnotateState={onMove,onBlock,onDown,onUp,onKey,box,dragBox,badge,prevCursor,prevSelect};"
    @"})";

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
@property (nonatomic, assign) BOOL annotating;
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
    if (self.annotating) {
        self.annotating = NO;
        char *tid = dupCString(self.tabID);
        goNativeWebViewAnnotateCancelled(tid);
        free(tid);
    }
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
    NSString *bodyStr = (NSString *)message.body;
    NSData *jsonData = [bodyStr dataUsingEncoding:NSUTF8StringEncoding];
    NSDictionary *parsed = jsonData ? [NSJSONSerialization JSONObjectWithData:jsonData options:0 error:nil] : nil;
    id rawKind = [parsed isKindOfClass:[NSDictionary class]] ? parsed[@"kind"] : nil;
    if (![rawKind isKindOfClass:[NSString class]]) return;
    NSString *kind = (NSString *)rawKind;

    if ([kind isEqualToString:@"annotate_cancelled"]) {
        if (!self.annotating) return;
        self.annotating = NO;
        char *tid = dupCString(self.tabID);
        goNativeWebViewAnnotateCancelled(tid);
        free(tid);
        return;
    }

    if ([kind isEqualToString:@"element_picked"] || [kind isEqualToString:@"region_picked"]) {
        if (!self.annotating) return;
        self.annotating = NO;
        NSString *tabIDCopy = [self.tabID copy];
        NSString *payloadCopy = [bodyStr copy];
        WKWebView *wv = self.webView;
        if (wv == nil) return;
        WKSnapshotConfiguration *cfg = [[WKSnapshotConfiguration alloc] init];
        [wv takeSnapshotWithConfiguration:cfg completionHandler:^(NSImage *snapshotImage, NSError *error) {
            NSString *b64 = @"";
            if (error == nil && snapshotImage != nil) {
                NSData *tiffData = [snapshotImage TIFFRepresentation];
                NSBitmapImageRep *rep = tiffData ? [NSBitmapImageRep imageRepWithData:tiffData] : nil;
                NSData *pngData = rep ? [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}] : nil;
                if (pngData != nil) {
                    b64 = [pngData base64EncodedStringWithOptions:0];
                }
            }
            char *tid = dupCString(tabIDCopy);
            char *pl = dupCString(payloadCopy);
            char *img = dupCString(b64);
            goNativeWebViewElementPicked(tid, pl, img);
            free(tid);
            free(pl);
            free(img);
        }];
        return;
    }

    char *tid = dupCString(self.tabID);
    char *payload = dupCString(bodyStr);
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

void conduitWebViewSetAnnotateMode(const char *tabID, bool enabled) {
    NSString *tid = tabID ? [NSString stringWithUTF8String:tabID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            ConduitWebViewTab *tab = tabsMap()[tid];
            if (tab == nil || tab.webView == nil) return;
            tab.annotating = enabled ? YES : NO;
            NSString *js = [NSString stringWithFormat:@"%@(%@);", kConduitAnnotatePickerJS, enabled ? @"true" : @"false"];
            [tab.webView evaluateJavaScript:js completionHandler:nil];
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

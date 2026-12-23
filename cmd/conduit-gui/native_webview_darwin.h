#ifndef CONDUIT_NATIVE_WEBVIEW_DARWIN_H
#define CONDUIT_NATIVE_WEBVIEW_DARWIN_H

#include <stdbool.h>

void conduitWebViewOpenTab(const char *tabID, const char *urlStr);
void conduitWebViewSetBounds(const char *tabID, double x, double y, double w, double h, bool visible);
void conduitWebViewHideAll(void);
void conduitWebViewNavigate(const char *tabID, const char *urlStr);
void conduitWebViewBack(const char *tabID);
void conduitWebViewForward(const char *tabID);
void conduitWebViewReload(const char *tabID);
void conduitWebViewCloseTab(const char *tabID);
void conduitWebViewCloseAll(void);
void conduitWebViewClearData(const char *tabID);
void conduitWebViewTakeScreenshot(const char *tabID, long long reqID);
void conduitWebViewSetAnnotateMode(const char *tabID, bool enabled);

// Exported Go callbacks
extern void goNativeWebViewStateChanged(char *tabID, char *title, char *url, int loading, int canBack, int canFwd);
extern void goNativeWebViewNewTabRequest(char *url);
extern void goNativeWebViewLogMessage(char *tabID, char *jsonPayload);
extern void goNativeWebViewElementPicked(char *tabID, char *jsonPayload, char *base64PNG);
extern void goNativeWebViewAnnotateCancelled(char *tabID);
extern void goNativeWebViewScreenshotDone(long long reqID, char *base64PNG, char *errMsg);

#endif

#ifndef CONDUIT_MENUBAR_DARWIN_H
#define CONDUIT_MENUBAR_DARWIN_H

// The three calls change the menu on the main thread, in the order they come.
void conduitMenuBarClear(void);
void conduitMenuBarAddSeparator(void);
void conduitMenuBarAddItem(int action, const char *title);

// Exported Go callback, on the main thread.
extern void goMenuBarClicked(int action);

#endif

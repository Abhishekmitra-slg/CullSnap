//go:build darwin

package macmenu

import (
	"cullsnap/internal/logger"
	"fmt"
	"sync"

	"github.com/ebitengine/purego/objc"
)

// The events the page gets instead of the native actions.
const (
	UndoEvent = "menu:undo"
	RedoEvent = "menu:redo"
)

var (
	// send is set once, before the menu can call the target.
	send func(event string)
	// pageHasKeys is replaced by tests, which have no window.
	pageHasKeys = webViewIsFirstResponder

	once   sync.Once
	target objc.ID
	errSet error
)

// Route points Undo and Redo of the application menu at the page: emit is
// called with UndoEvent or RedoEvent. It may be called from any thread, once
// the menu is there.
func Route(emit func(event string)) {
	send = emit
	t, err := editTarget()
	if err != nil {
		logger.Log.Error("macmenu: Undo and Redo of the menu stay as they were", "error", err)
		return
	}
	// AppKit only lets the main thread change a menu.
	t.Send(objc.RegisterName("performSelectorOnMainThread:withObject:waitUntilDone:"),
		objc.RegisterName("cullsnapRetarget:"), objc.ID(0), false)
}

// editTarget is the one object the two entries are pointed at. A menu does not
// keep its targets alive, so it is never released.
func editTarget() (objc.ID, error) {
	once.Do(func() {
		class, err := objc.RegisterClass("CullSnapEditTarget", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
			{Cmd: objc.RegisterName("cullsnapUndo:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
				choose(UndoEvent, "undo:", sender)
			}},
			{Cmd: objc.RegisterName("cullsnapRedo:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
				choose(RedoEvent, "redo:", sender)
			}},
			{Cmd: objc.RegisterName("cullsnapRetarget:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				menu := application().Send(objc.RegisterName("mainMenu"))
				found := retarget(menu, self)
				logger.Log.Debug("macmenu: pointed the menu's entries at the page", "entries", found)
			}},
		})
		if err != nil {
			errSet = fmt.Errorf("failed to register the menu's target: %w", err)
			return
		}
		target = objc.ID(class).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("init"))
	})
	return target, errSet
}

func application() objc.ID {
	return objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
}

// choose handles one of the two entries. In a native window, such as a file
// dialog, the entry keeps doing what it did before.
func choose(event, native string, sender objc.ID) {
	if !pageHasKeys() {
		application().Send(objc.RegisterName("sendAction:to:from:"), objc.RegisterName(native), objc.ID(0), sender)
		return
	}
	// The menu calls on the main thread, which an event must not hold up.
	go send(event)
}

func webViewIsFirstResponder() bool {
	window := application().Send(objc.RegisterName("keyWindow"))
	if window == 0 {
		return false
	}
	responder := window.Send(objc.RegisterName("firstResponder"))
	webView := objc.GetClass("WKWebView")
	return responder != 0 && webView != 0 &&
		objc.Send[bool](responder, objc.RegisterName("isKindOfClass:"), webView)
}

// retarget points every undo: and redo: entry of a menu and its submenus at the
// target, and returns how many it found.
func retarget(menu, to objc.ID) int {
	if menu == 0 {
		return 0
	}
	replacements := map[objc.SEL]objc.SEL{
		objc.RegisterName("undo:"): objc.RegisterName("cullsnapUndo:"),
		objc.RegisterName("redo:"): objc.RegisterName("cullsnapRedo:"),
	}
	found := 0
	count := objc.Send[int](menu, objc.RegisterName("numberOfItems"))
	for i := range count {
		item := menu.Send(objc.RegisterName("itemAtIndex:"), i)
		if replacement, ok := replacements[objc.Send[objc.SEL](item, objc.RegisterName("action"))]; ok {
			item.Send(objc.RegisterName("setTarget:"), to)
			item.Send(objc.RegisterName("setAction:"), replacement)
			found++
		}
		found += retarget(item.Send(objc.RegisterName("submenu")), to)
	}
	return found
}

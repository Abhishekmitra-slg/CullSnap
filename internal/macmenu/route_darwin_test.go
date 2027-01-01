//go:build darwin

package macmenu

import (
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/stretchr/testify/require"
)

// AppKit wants its menus on the main thread, which only TestMain runs on.
func init() { runtime.LockOSThread() }

type outcome struct {
	found                             int
	undoAction, redoAction, cutAction string
	loadErr, targetErr                error
}

var got outcome

var events = make(chan string, 4)

func TestMain(m *testing.M) {
	got = useAMenu()
	os.Exit(m.Run())
}

// useAMenu builds a menu as Wails does, points it at the page and picks Undo
// and Redo as a click would.
func useAMenu() (result outcome) {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		result.loadErr = err
		return result
	}
	send = func(event string) { events <- event }
	pageHasKeys = func() bool { return true }
	t, err := editTarget()
	if err != nil {
		result.targetErr = err
		return result
	}

	sel := objc.RegisterName
	text := func(s string) objc.ID {
		return objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), s)
	}
	newMenu := func() objc.ID {
		return objc.ID(objc.GetClass("NSMenu")).Send(sel("alloc")).Send(sel("initWithTitle:"), text("menu"))
	}
	add := func(menu objc.ID, action string) objc.ID {
		return menu.Send(sel("addItemWithTitle:action:keyEquivalent:"), text(action), sel(action), text(""))
	}

	main, edit := newMenu(), newMenu()
	holder := add(main, "submenuAction:")
	holder.Send(sel("setSubmenu:"), edit)
	undo, redo, cut := add(edit, "undo:"), add(edit, "redo:"), add(edit, "cut:")

	result.found = retarget(main, t)
	name := func(item objc.ID) string {
		s := objc.Send[objc.SEL](item, sel("action"))
		for _, n := range []string{"cullsnapUndo:", "cullsnapRedo:", "cut:", "undo:", "redo:"} {
			if s == sel(n) {
				return n
			}
		}
		return ""
	}
	result.undoAction, result.redoAction, result.cutAction = name(undo), name(redo), name(cut)
	for _, item := range []objc.ID{undo, redo} {
		to := item.Send(sel("target"))
		to.Send(objc.Send[objc.SEL](item, sel("action")), item)
	}
	return result
}

func TestUndoAndRedoOfTheMenuReachThePage(t *testing.T) {
	require.NoError(t, got.loadErr)
	require.NoError(t, got.targetErr)
	require.Equal(t, 2, got.found)
	require.Equal(t, "cullsnapUndo:", got.undoAction)
	require.Equal(t, "cullsnapRedo:", got.redoAction)
	require.Equal(t, "cut:", got.cutAction, "the other entries keep their native actions")

	var sent []string
	for range 2 {
		select {
		case event := <-events:
			sent = append(sent, event)
		case <-time.After(5 * time.Second):
			t.Fatal("no event came")
		}
	}
	require.ElementsMatch(t, []string{UndoEvent, RedoEvent}, sent)
}

// Package macmenu makes Undo and Redo of the Mac's Edit menu reach the page.
//
// Wails builds that menu as a whole, so that Cut, Copy and Paste work in text
// boxes, and its Undo and Redo only undo typing: the page never hears of them.
// Wails offers no way to replace single entries, so they are pointed at an
// object of our own once the menu exists. Done through purego, without cgo.
//
// It does nothing on other systems, which have no such menu.
package macmenu

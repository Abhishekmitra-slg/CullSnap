//go:build !darwin

package macmenu

// Route does nothing here.
func Route(func(event string)) {}

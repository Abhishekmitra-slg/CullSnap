//go:build darwin || linux || windows

package device

// findDevice is a variable so that tests can stand in for a connected device.
var findDevice = lookupDeviceBySerial

// CheckTarget reports whether photos from the device may be imported into
// baseDir. Callers use it before they create anything there.
func CheckTarget(serial, baseDir string) error {
	dev, _ := findDevice(serial)
	return checkNotOnDevice(dev, baseDir)
}

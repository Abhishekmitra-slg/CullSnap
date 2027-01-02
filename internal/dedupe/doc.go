// Package dedupe finds photos that look alike by a perceptual hash and rates them,
// so that the best of a group can be proposed. It works on the cached thumbnails
// and not on the originals, because reading those from a USB drive is slow.
package dedupe

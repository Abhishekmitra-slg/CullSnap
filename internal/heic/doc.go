// Package heic decodes HEIC and HEIF photos: with sips on a Mac, elsewhere with its
// own reader of the container and FFmpeg for the tiles, because FFmpeg alone
// returns a single tile of a phone's photo.
package heic

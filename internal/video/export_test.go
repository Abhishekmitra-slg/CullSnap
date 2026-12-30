package video

// UseRealFFmpeg lets tests of other packages run with the ffmpeg on PATH. Tests
// that need it live in this folder as package video_test, so that the app itself
// has no way to use a binary that was not verified.
var UseRealFFmpeg = useRealFFmpeg

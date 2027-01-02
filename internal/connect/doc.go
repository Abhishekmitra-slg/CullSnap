// Package connect lets programs of the person's own into the running app: it
// keeps their connections and secrets and takes them on a socket that only this
// user can reach. What they may then do is not decided here but by the gate of
// internal/permission, for the scope that serves them.
//
// A program may name the folder of a call. The name is compared with the folders
// it may see before the disk is asked about it, and every look at a folder goes
// through looks, as a drive can hang.
package connect

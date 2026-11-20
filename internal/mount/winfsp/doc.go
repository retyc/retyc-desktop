// Package winfsp mounts the datarooms on Windows through WinFsp, the
// filesystem driver the installer ships, with the cgofuse binding: a thin
// glue that hands every FUSE operation to the platform-neutral filesystem of
// package fusefs, and a mount.Mounter on a drive letter.
//
// cgofuse loads the WinFsp DLL at run time on Windows, without cgo: the
// agent keeps building with CGO_ENABLED=0. Every other file of the package
// is Windows-only; elsewhere the package is empty.
package winfsp

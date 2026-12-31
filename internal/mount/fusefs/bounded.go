package fusefs

import (
	"context"
	"time"

	"github.com/retyc/retyc-cli/core/vfs"
)

// metadataTimeout bounds each call that lists, looks up or changes nodes. The
// API client bounds the wait for an answer, not an answer that never ends: a
// server that stalls would hold a thread of the drive for good. It is long
// enough for a large folder, and for the default waits of a rate limit.
const metadataTimeout = 10 * time.Minute

// boundedTree is the tree with a deadline on its metadata calls. Those that
// carry content have none, for a slow link or a large file is no failure.
type boundedTree struct{ *vfs.FS }

func (t boundedTree) DataroomByName(ctx context.Context, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.DataroomByName(ctx, name)
}

func (t boundedTree) Datarooms(ctx context.Context) ([]vfs.DataroomInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.Datarooms(ctx)
}

func (t boundedTree) Access(ctx context.Context, drID string) (vfs.Access, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.Access(ctx, drID)
}

func (t boundedTree) Quota(ctx context.Context, drID string) (used, free int64, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.Quota(ctx, drID)
}

func (t boundedTree) Lookup(ctx context.Context, drID, parent, name string) (vfs.Node, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.Lookup(ctx, drID, parent, name)
}

func (t boundedTree) ReadDir(ctx context.Context, drID, dir string) ([]vfs.Node, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.ReadDir(ctx, drID, dir)
}

func (t boundedTree) Mkdir(ctx context.Context, drID, dir string) (vfs.Node, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.Mkdir(ctx, drID, dir)
}

func (t boundedTree) Remove(ctx context.Context, drID, p string, recursive bool) error {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.Remove(ctx, drID, p, recursive)
}

func (t boundedTree) Rename(ctx context.Context, drID, from, to string, replace bool) error {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.Rename(ctx, drID, from, to, replace)
}

func (t boundedTree) SetModTime(ctx context.Context, drID, p string, mtime time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	return t.FS.SetModTime(ctx, drID, p, mtime)
}

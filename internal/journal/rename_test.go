package journal

import (
	"testing"
	"time"

	"github.com/tofarr/fusey/internal/index"
)

func TestJournaledIndexRenameOntoSelfRecordsNothing(t *testing.T) {
	idx := index.New(4096)
	j := New(true)
	ji := Wrap(idx, j)
	now := time.Now().UnixNano()

	ino, _ := ji.CreateInode(index.Regular, 0o644, 0, 0, 0, now)
	_ = ji.AddDirEntry(1, "f", ino, now+1)
	before := j.BufferLen()

	if err := ji.Rename(1, "f", 1, "f", now+2); err != nil {
		t.Fatalf("rename onto itself: %v", err)
	}

	// A DeleteInode here would make replaying the journal delete the file.
	if got := j.BufferLen() - before; got != 0 {
		t.Errorf("recorded %d ops for a no-op rename: %+v", got, j.buffer[before:])
	}
	if got, ok := ji.Lookup(1, "f"); !ok || got != ino {
		t.Errorf("entry f: got %d, %v; want %d, true", got, ok, ino)
	}
}

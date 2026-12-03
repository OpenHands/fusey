package index

import "testing"

func TestRenameOntoSelfIsNoop(t *testing.T) {
	idx := New(4096)
	n := now()
	ino, err := idx.MakeFile(RootIno, "f", 0o644, 0, 0, 0, n)
	if err != nil {
		t.Fatal(err)
	}
	if err := idx.WriteExtent(ino, Extent{ChunkID: "chunk-00000000", Length: 10}, n); err != nil {
		t.Fatal(err)
	}

	if err := idx.Rename(RootIno, "f", RootIno, "f", n+1); err != nil {
		t.Fatalf("rename onto itself: %v", err)
	}

	got, ok := idx.Lookup(RootIno, "f")
	if !ok || got != ino {
		t.Fatalf("entry f: got %d, %v; want %d, true", got, ok, ino)
	}
	inode, ok := idx.GetInode(ino)
	if !ok {
		t.Fatal("inode was freed by renaming onto itself")
	}
	if inode.Nlink != 1 || inode.Size != 10 {
		t.Errorf("inode changed: nlink=%d size=%d, want 1, 10", inode.Nlink, inode.Size)
	}
	if exts, _ := idx.GetExtents(ino); len(exts) != 1 {
		t.Errorf("extents lost: %+v", exts)
	}
	checkInvariants(t, idx)

	// The entry must still be usable afterwards.
	if err := idx.Rename(RootIno, "f", RootIno, "g", n+2); err != nil {
		t.Fatalf("rename after no-op: %v", err)
	}
	checkInvariants(t, idx)
}

func TestRenameBetweenHardLinksKeepsBothNames(t *testing.T) {
	idx := New(4096)
	n := now()
	ino, _ := idx.MakeFile(RootIno, "a", 0o644, 0, 0, 0, n)
	if err := idx.AddDirEntry(RootIno, "b", ino, n); err != nil {
		t.Fatal(err)
	}

	if err := idx.Rename(RootIno, "a", RootIno, "b", n+1); err != nil {
		t.Fatalf("rename between hard links: %v", err)
	}

	for _, name := range []string{"a", "b"} {
		if got, ok := idx.Lookup(RootIno, name); !ok || got != ino {
			t.Errorf("entry %q: got %d, %v; want %d, true", name, got, ok, ino)
		}
	}
	if inode, _ := idx.GetInode(ino); inode.Nlink != 2 {
		t.Errorf("nlink=%d, want 2", inode.Nlink)
	}
	checkInvariants(t, idx)
}

func TestRenameDirectoryOntoSelfIsNoop(t *testing.T) {
	idx := New(4096)
	n := now()
	dir, _ := idx.MakeDir(RootIno, "d", 0o755, 0, 0, n)
	if _, err := idx.MakeFile(dir, "child", 0o644, 0, 0, 0, n); err != nil {
		t.Fatal(err)
	}

	if err := idx.Rename(RootIno, "d", RootIno, "d", n+1); err != nil {
		t.Fatalf("rename non-empty directory onto itself: %v", err)
	}

	if got, ok := idx.Lookup(RootIno, "d"); !ok || got != dir {
		t.Errorf("entry d: got %d, %v; want %d, true", got, ok, dir)
	}
	if _, ok := idx.Lookup(dir, "child"); !ok {
		t.Error("directory contents lost")
	}
	checkInvariants(t, idx)
}

func TestRenameMissingSourceStillFails(t *testing.T) {
	idx := New(4096)
	if err := idx.Rename(RootIno, "nope", RootIno, "nope", now()); err == nil {
		t.Error("want error renaming a nonexistent source onto itself")
	}
}

package index

import (
	"fmt"
	"math/rand"
	"testing"
)

func newFile(t *testing.T) (*Index, uint64) {
	t.Helper()
	idx := New(4096)
	n := now()
	ino, err := idx.CreateInode(Regular, 0o644, 0, 0, 0, n)
	if err != nil {
		t.Fatal(err)
	}
	if err := idx.AddDirEntry(RootIno, "f", ino, n); err != nil {
		t.Fatal(err)
	}
	return idx, ino
}

func TestWriteExtentMergesSequentialWrites(t *testing.T) {
	idx, ino := newFile(t)
	for i := int64(0); i < 1000; i++ {
		ext := Extent{ChunkID: "c0", ChunkOffset: i * 4096, Length: 4096, FileOffset: i * 4096}
		if err := idx.WriteExtent(ino, ext, now()); err != nil {
			t.Fatal(err)
		}
	}
	exts, _ := idx.GetExtents(ino)
	if len(exts) != 1 {
		t.Fatalf("got %d extents, want 1: contiguous writes in one chunk should merge", len(exts))
	}
	if want := (Extent{ChunkID: "c0", ChunkOffset: 0, Length: 1000 * 4096, FileOffset: 0}); exts[0] != want {
		t.Errorf("got %+v, want %+v", exts[0], want)
	}
	checkInvariants(t, idx)
}

func TestWriteExtentDoesNotMergeAcrossChunksOrGaps(t *testing.T) {
	idx, ino := newFile(t)
	writes := []Extent{
		{ChunkID: "c0", ChunkOffset: 0, Length: 10, FileOffset: 0},
		{ChunkID: "c1", ChunkOffset: 0, Length: 10, FileOffset: 10},  // different chunk
		{ChunkID: "c1", ChunkOffset: 50, Length: 10, FileOffset: 20}, // chunk-offset gap
		{ChunkID: "c1", ChunkOffset: 60, Length: 10, FileOffset: 40}, // file gap
	}
	for _, w := range writes {
		if err := idx.WriteExtent(ino, w, now()); err != nil {
			t.Fatal(err)
		}
	}
	exts, _ := idx.GetExtents(ino)
	if len(exts) != len(writes) {
		t.Fatalf("got %d extents, want %d: %+v", len(exts), len(writes), exts)
	}
}

func TestWriteExtentOverwriteMiddleSplitsExtent(t *testing.T) {
	idx, ino := newFile(t)
	idx.WriteExtent(ino, Extent{ChunkID: "c0", ChunkOffset: 0, Length: 100, FileOffset: 0}, now())
	idx.WriteExtent(ino, Extent{ChunkID: "c1", ChunkOffset: 500, Length: 20, FileOffset: 40}, now())

	want := []Extent{
		{ChunkID: "c0", ChunkOffset: 0, Length: 40, FileOffset: 0},
		{ChunkID: "c1", ChunkOffset: 500, Length: 20, FileOffset: 40},
		{ChunkID: "c0", ChunkOffset: 60, Length: 40, FileOffset: 60},
	}
	got, _ := idx.GetExtents(ino)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestExtentsInRange(t *testing.T) {
	idx, ino := newFile(t)
	for i := int64(0); i < 10; i++ {
		// Distinct chunks so nothing merges: file bytes [i*10, i*10+10).
		idx.WriteExtent(ino, Extent{ChunkID: fmt.Sprintf("c%d", i), Length: 10, FileOffset: i * 10}, now())
	}
	cases := []struct {
		off, end int64
		first    int64
		count    int
	}{
		{0, 100, 0, 10},
		{0, 1, 0, 1},
		{9, 11, 0, 2},
		{10, 20, 1, 1},
		{95, 100, 9, 1},
		{100, 200, 0, 0},
		{35, 36, 3, 1},
	}
	for _, c := range cases {
		got, ok := idx.ExtentsInRange(ino, c.off, c.end)
		if !ok {
			t.Fatalf("[%d,%d): no extents", c.off, c.end)
		}
		if len(got) != c.count {
			t.Errorf("[%d,%d): got %d extents, want %d: %+v", c.off, c.end, len(got), c.count, got)
			continue
		}
		if c.count > 0 && got[0].FileOffset != c.first*10 {
			t.Errorf("[%d,%d): first extent at %d, want %d", c.off, c.end, got[0].FileOffset, c.first*10)
		}
	}
	if _, ok := idx.ExtentsInRange(9999, 0, 1); ok {
		t.Error("unknown inode: want ok=false")
	}
}

// TestWriteExtentRandomAgainstModel applies random overlapping writes and
// checks the extent list against a byte-by-byte model, plus the sorted /
// non-overlapping invariant that ExtentsInRange depends on.
func TestWriteExtentRandomAgainstModel(t *testing.T) {
	type loc struct {
		chunk string
		off   int64
	}
	const fileSize = 512
	rng := rand.New(rand.NewSource(1))
	idx, ino := newFile(t)
	model := map[int64]loc{}

	for i := 0; i < 2000; i++ {
		fileOff := rng.Int63n(fileSize)
		length := 1 + rng.Int63n(40)
		chunk := fmt.Sprintf("c%d", rng.Intn(3))
		chunkOff := rng.Int63n(4) * 8
		if rng.Intn(2) == 0 && len(model) > 0 {
			// Often continue the previous write so merging is exercised.
			chunkOff = 1000 + int64(i)*100
		}
		for b := int64(0); b < length; b++ {
			model[fileOff+b] = loc{chunk, chunkOff + b}
		}
		if err := idx.WriteExtent(ino, Extent{ChunkID: chunk, ChunkOffset: chunkOff, Length: length, FileOffset: fileOff}, now()); err != nil {
			t.Fatal(err)
		}

		exts, _ := idx.GetExtents(ino)
		var prevEnd int64 = -1
		got := map[int64]loc{}
		for _, e := range exts {
			if e.Length <= 0 {
				t.Fatalf("step %d: non-positive extent %+v", i, e)
			}
			if e.FileOffset < prevEnd {
				t.Fatalf("step %d: extents unsorted or overlapping at %+v (prevEnd %d)", i, e, prevEnd)
			}
			prevEnd = e.FileOffset + e.Length
			for b := int64(0); b < e.Length; b++ {
				got[e.FileOffset+b] = loc{e.ChunkID, e.ChunkOffset + b}
			}
		}
		if len(got) != len(model) {
			t.Fatalf("step %d: extents cover %d bytes, model %d", i, len(got), len(model))
		}
		for k, v := range model {
			if got[k] != v {
				t.Fatalf("step %d: byte %d maps to %+v, want %+v", i, k, got[k], v)
			}
		}
	}
}

func TestSnapshotRoundTripBeyondDefaultCBORLimits(t *testing.T) {
	idx, ino := newFile(t)
	// Alternate chunks so extents cannot merge: > 131072 extents in one file.
	const n = 140000
	idx.mu.Lock()
	exts := make([]Extent, n)
	for i := range exts {
		exts[i] = Extent{ChunkID: fmt.Sprintf("chunk-%08d", i%2), ChunkOffset: int64(i) * 10, Length: 10, FileOffset: int64(i) * 10}
	}
	idx.extents[ino] = exts
	idx.inodes[ino].Size = n * 10
	idx.mu.Unlock()

	data, err := Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Unmarshal(data, 4096)
	if err != nil {
		t.Fatalf("Unmarshal of an index with %d extents: %v", n, err)
	}
	got, _ := restored.GetExtents(ino)
	if len(got) != n {
		t.Errorf("restored %d extents, want %d", len(got), n)
	}
}

func TestFromSnapshotSortsLegacyExtentOrder(t *testing.T) {
	snap := &Snapshot{
		Inodes: map[uint64]*Inode{RootIno: {Ino: RootIno, FileType: Directory}, 2: {Ino: 2, FileType: Regular, Size: 30}},
		ExtentMap: map[uint64][]Extent{2: {
			{ChunkID: "c0", Length: 10, FileOffset: 20},
			{ChunkID: "c0", Length: 10, FileOffset: 0},
			{ChunkID: "c0", Length: 10, FileOffset: 10},
		}},
		NextIno: 3,
	}
	idx := FromSnapshot(snap, 4096)
	got, ok := idx.ExtentsInRange(2, 10, 20)
	if !ok || len(got) != 1 || got[0].FileOffset != 10 {
		t.Errorf("got %+v, want the single extent at offset 10", got)
	}
}

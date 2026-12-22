package ndb

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	slotMagic = 'S' | 'l'<<8 | 'o'<<16 | 't'<<24
	blobMagic = 'B' | 'l'<<8 | 'b'<<16 | 'S'<<24
)

// blob is a blob at block off of a file.
type blob struct {
	off    uint32
	header ndbBlobHeader
	data   string
}

// file writes an NDB file of the given number of blocks, with one page of slots,
// the first ones as given, and the blobs.
func file(t *testing.T, blocks int64, slots []ndbSlotEntry, blobs []blob) string {
	name := filepath.Join(t.TempDir(), "Packages.db")
	f, err := os.Create(name)
	require.NoError(t, err)
	defer f.Close()
	write := func(v any) { require.NoError(t, binary.Write(f, binary.LittleEndian, v)) }
	write(ndbHeader{HeaderMagic: NDB_HeaderMagic, SlotNPages: 1})
	all := make([]ndbSlotEntry, NDB_SlotEntriesPerPage-2)
	copy(all, slots)
	for i := range all {
		all[i].SlotMagic = slotMagic
	}
	write(all)
	for _, b := range blobs {
		_, err := f.Seek(int64(b.off)*blockSize, io.SeekStart)
		require.NoError(t, err)
		write(b.header)
		write([]byte(b.data))
	}
	require.NoError(t, f.Truncate(blocks*blockSize))
	return name
}

func TestRead(t *testing.T) {
	// A blob of 100 bytes takes 8 blocks, one of 101 bytes takes 9.
	one, two := strings.Repeat("1", 100), strings.Repeat("2", 101)
	head := func(pkg, n uint32) ndbBlobHeader {
		return ndbBlobHeader{BlobMagic: blobMagic, PkgIndex: pkg, BlobLen: n}
	}
	tests := []struct {
		name    string
		blocks  int64
		slots   []ndbSlotEntry
		blobs   []blob
		want    []string
		wantErr string
	}{
		{
			name:   "blobs in the order of their slots",
			blocks: 273,
			slots:  []ndbSlotEntry{{PkgIndex: 2, BlkOffset: 264, BlkCount: 9}, {}, {PkgIndex: 1, BlkOffset: 256, BlkCount: 8}},
			blobs:  []blob{{256, head(1, 100), one}, {264, head(2, 101), two}},
			want:   []string{two, one},
		},
		{
			name:    "bad blob magic",
			blocks:  273,
			slots:   []ndbSlotEntry{{PkgIndex: 1, BlkOffset: 256, BlkCount: 8}, {PkgIndex: 2, BlkOffset: 264, BlkCount: 9}},
			blobs:   []blob{{256, ndbBlobHeader{PkgIndex: 1, BlobLen: 100}, one}, {264, head(2, 101), two}},
			wantErr: "unexpected NDB blob Magic for pkg 1: 0",
		},
		{
			name:    "blob of another package",
			blocks:  273,
			slots:   []ndbSlotEntry{{PkgIndex: 1, BlkOffset: 256, BlkCount: 8}, {PkgIndex: 2, BlkOffset: 264, BlkCount: 9}},
			blobs:   []blob{{256, head(3, 100), one}, {264, head(2, 101), two}},
			wantErr: "failed to find NDB blob for pkg 1",
		},
		{
			name:    "blob longer than its blocks",
			blocks:  264,
			slots:   []ndbSlotEntry{{PkgIndex: 1, BlkOffset: 256, BlkCount: 8}},
			blobs:   []blob{{256, head(1, 101), two}},
			wantErr: "unexpected length of the NDB blob for pkg 1: 101 in 8 blocks",
		},
		{
			name:    "blob shorter than its blocks",
			blocks:  265,
			slots:   []ndbSlotEntry{{PkgIndex: 1, BlkOffset: 256, BlkCount: 9}},
			blobs:   []blob{{256, head(1, 100), one}},
			wantErr: "unexpected length of the NDB blob for pkg 1: 100 in 9 blocks",
		},
		{
			name:    "blob longer than rpm reads",
			blocks:  1 << 25,
			slots:   []ndbSlotEntry{{PkgIndex: 1, BlkOffset: 256, BlkCount: 1<<24 + 2}},
			blobs:   []blob{{256, head(1, maxBlobLen+1), one}},
			wantErr: "unexpected length of the NDB blob for pkg 1: 268435457 in 16777218 blocks",
		},
		{
			name:    "blob past the file",
			blocks:  272,
			slots:   []ndbSlotEntry{{PkgIndex: 1, BlkOffset: 256, BlkCount: 8}, {PkgIndex: 2, BlkOffset: 264, BlkCount: 9}},
			blobs:   []blob{{256, head(1, 100), one}, {264, head(2, 101), two}},
			wantErr: "the NDB blob for pkg 2 ends past the file",
		},
		{
			name:    "blobs that share a block",
			blocks:  273,
			slots:   []ndbSlotEntry{{PkgIndex: 2, BlkOffset: 263, BlkCount: 9}, {PkgIndex: 1, BlkOffset: 256, BlkCount: 8}},
			blobs:   []blob{{256, head(1, 100), one}, {263, head(2, 101), two}},
			wantErr: "the NDB blob for pkg 2 overlaps another",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, err := Open(file(t, tt.blocks, tt.slots, tt.blobs))
			require.NoError(t, err)
			defer db.Close()

			var got []string
			for e := range db.Read() {
				require.NoError(t, err, "an entry follows the error")
				if err = e.Err; err == nil {
					got = append(got, string(e.Value))
				}
			}
			assert.Equal(t, tt.want, got)
			if tt.wantErr != "" {
				assert.EqualError(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

package bdb

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pageSize = 512

// page returns a page with the given header fields, of the given type.
func page(typ PageType, next uint32, entries, free uint16) []byte {
	b := make([]byte, pageSize)
	binary.LittleEndian.PutUint32(b[16:], next)
	binary.LittleEndian.PutUint16(b[20:], entries)
	binary.LittleEndian.PutUint16(b[22:], free)
	b[25] = typ
	return b
}

// values returns a hash page whose pairs have their values at offs, each a
// reference to a chain of overflow pages that starts at chain.
func values(chain uint32, offs ...uint16) []byte {
	b := page(HashPageType, 0, uint16(2*len(offs)), 0)
	for i, off := range offs {
		binary.LittleEndian.PutUint16(b[PageHeaderSize+4*i+2:], off)
		if int(off)+8 <= pageSize {
			b[off] = HashOffIndexPageType
			binary.LittleEndian.PutUint32(b[off+4:], chain)
		}
	}
	return b
}

// overflow returns an overflow page that holds data, followed by the page next.
func overflow(next uint32, data string) []byte {
	b := page(OverflowPageType, next, 1, uint16(len(data)))
	copy(b[PageHeaderSize:], data)
	return b
}

// open opens a database of the given pages, after its metadata page.
func open(t *testing.T, pages ...[]byte) *BerkeleyDB {
	meta := page(HashMetadataPageType, 0, 0, 0)
	binary.LittleEndian.PutUint32(meta[12:], HashMagicNumber)
	binary.LittleEndian.PutUint32(meta[20:], pageSize)
	binary.LittleEndian.PutUint32(meta[32:], uint32(len(pages)))
	for _, p := range pages {
		meta = append(meta, p...)
	}
	name := filepath.Join(t.TempDir(), "Packages")
	require.NoError(t, os.WriteFile(name, meta, 0o600))
	db, err := Open(name)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestRead(t *testing.T) {
	tests := []struct {
		name    string
		pages   [][]byte
		want    []string
		wantErr string
	}{
		{
			name:  "values of one page and of two",
			pages: [][]byte{values(2, 480), overflow(0, "one"), values(4, 500), overflow(5, "two"), overflow(0, "three")},
			want:  []string{"one", string(overflow(5, "two")[PageHeaderSize:]) + "three"},
		},
		{
			name:  "value that fills its page",
			pages: [][]byte{values(2, 480), page(OverflowPageType, 0, 1, pageSize-PageHeaderSize)},
			want:  []string{string(make([]byte, pageSize-PageHeaderSize))},
		},
		{
			name:    "more entries than the page holds",
			pages:   [][]byte{page(HashPageType, 0, 244, 0)},
			wantErr: "244 entries end past the page",
		},
		{
			name:    "value past the end of the page",
			pages:   [][]byte{values(2, pageSize), overflow(0, "one")},
			wantErr: "value at offset 512 past the page",
		},
		{
			name:    "value cut by the end of the page",
			pages:   [][]byte{values(2, 504), overflow(0, "one")},
			wantErr: "value at offset 504 is cut",
		},
		{
			name:    "last page longer than a page",
			pages:   [][]byte{values(2, 480), page(OverflowPageType, 0, 1, pageSize-PageHeaderSize+1)},
			wantErr: "content of page=2 ends past the page",
		},
		{
			name:    "page past 4 GiB, whose offset is that of page 2 in 32 bits",
			pages:   [][]byte{values(1<<23+2, 480), overflow(0, "one")},
			wantErr: "failed to read page=8388610",
		},
		{
			name:    "chain through a page of another type",
			pages:   [][]byte{values(1, 480)},
			wantErr: "unexpected type of overflow page=1",
		},
		{
			name:    "chain that loops",
			pages:   [][]byte{values(2, 480), overflow(3, ""), overflow(2, "")},
			wantErr: "overflow page=2 is used twice",
		},
		{
			name:    "values that share a page",
			pages:   [][]byte{values(2, 440, 452), overflow(0, "one"), values(2, 480)},
			want:    []string{"one"},
			wantErr: "overflow page=2 is used twice",
		},
		{
			name:    "values of two pages that share a page",
			pages:   [][]byte{values(2, 480), overflow(0, "one"), values(2, 480)},
			want:    []string{"one"},
			wantErr: "overflow page=2 is used twice",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			var err error
			for e := range open(t, tt.pages...).Read() {
				require.NoError(t, err, "an entry follows the error")
				if err = e.Err; err == nil {
					got = append(got, string(e.Value))
				}
			}
			assert.Equal(t, tt.want, got)
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

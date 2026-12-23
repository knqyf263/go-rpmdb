package rpmdb

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

//
func Test_headerImport(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{
			// found by fuzzer
			name: "negative il",
			data: []byte{0xe3, 0x30, 0x30, 0x30, 0x30, 0x30, 0x30, 0x30},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				_, _ = headerImport(tt.data)
			})
		})
	}
}

// header returns a header of the given index entries and data, which gives il
// and dl as its lengths.
func header(il, dl int32, entries []entryInfo, data string) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(il))
	b = binary.BigEndian.AppendUint32(b, uint32(dl))
	for _, e := range entries {
		b = binary.BigEndian.AppendUint32(b, uint32(e.Tag))
		b = binary.BigEndian.AppendUint32(b, e.Type)
		b = binary.BigEndian.AppendUint32(b, uint32(e.Offset))
		b = binary.BigEndian.AppendUint32(b, e.Count)
	}
	return append(b, data...)
}

func Test_headerImport_malformed(t *testing.T) {
	name := entryInfo{Tag: RPMTAG_NAME, Type: RPM_STRING_TYPE, Count: 1}
	region := entryInfo{Tag: RPMTAG_HEADERIMMUTABLE, Type: RPM_BIN_TYPE, Offset: 4, Count: uint32(REGION_TAG_COUNT)}
	// A trailer whose offset gives a region of no index entries.
	trailer := string(header(RPMTAG_HEADERIMMUTABLE, RPM_BIN_TYPE, nil, "\x00\x00\x00\x00\x00\x00\x00\x10"))
	long := make([]byte, 8+16+headerMaxbytes)
	copy(long, header(1, headerMaxbytes, []entryInfo{name}, ""))
	// many returns a header of n index entries of one byte each.
	many := func(n int32) []byte {
		entries := make([]entryInfo, n)
		for i := range entries {
			entries[i] = entryInfo{Tag: RPMTAG_NAME + int32(i), Type: RPM_INT8_TYPE, Offset: int32(i), Count: 1}
		}
		return header(n, n, entries, string(make([]byte, n)))
	}
	tests := []struct {
		name    string
		data    []byte
		wantErr string
	}{
		{
			name: "one tag",
			data: header(1, 4, []entryInfo{name}, "abc\x00"),
		},
		{
			name:    "more index entries than the data holds",
			data:    header(0x7fffffff, 0, nil, ""),
			wantErr: "blob size(8) BAD",
		},
		{
			name:    "more data than the data holds",
			data:    header(1, 5, []entryInfo{name}, "abc\x00"),
			wantErr: "blob size(28) BAD",
		},
		{
			name:    "more data than a header may have",
			data:    long,
			wantErr: "blob size(268435480) BAD",
		},
		{
			name: "as many index entries as a header may have",
			data: many(headerMaxTags),
		},
		{
			name:    "more index entries than a header may have",
			data:    many(headerMaxTags + 1),
			wantErr: "no. of tags(65536) out of range",
		},
		{
			name: "more strings than the data holds",
			data: header(1, 4, []entryInfo{{Tag: RPMTAG_BASENAMES, Type: RPM_STRING_ARRAY_TYPE, Count: 0xffffffff}}, "abc\x00"),
		},
		{
			name:    "region of no index entries",
			data:    header(2, 20, []entryInfo{region, name}, "abc\x00"+trailer),
			wantErr: "invalid region length",
		},
		{
			name:    "index entries that share data",
			data:    header(3, 4, []entryInfo{name, name, name}, "abc\x00"),
			wantErr: "invalid offset info",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			_, err := headerImport(tt.data)
			assert.Less(t, time.Since(start), 10*time.Second)
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

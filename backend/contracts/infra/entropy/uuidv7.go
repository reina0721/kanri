package entropy

import (
	"encoding/binary"
	"fmt"
	"io"
	"time"
)

// UUIDv7 encodes an RFC 9562 version 7 UUID (lowercase, time-ordered Unix ms prefix)
// using only the Go standard library (no database/sql dependency).
func UUIDv7(source io.Reader) (string, error) {
	return UUIDv7At(source, time.Now())
}

// UUIDv7At encodes an RFC 9562 version 7 UUID for a caller-supplied timestamp.
func UUIDv7At(source io.Reader, ts time.Time) (string, error) {
	var id [16]byte
	ms := ts.UnixMilli()
	if ms < 0 {
		ms = 0
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(ms))
	copy(id[0:6], buf[2:8])
	if _, err := io.ReadFull(Reader(source), id[6:]); err != nil {
		return "", err
	}
	id[6] = (id[6] & 0x0f) | 0x70
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), nil
}

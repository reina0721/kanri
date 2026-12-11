package localdriver

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

const (
	defaultEncChunkSize = 64 << 10 // 64 KiB plaintext chunks for O(1) Range seeking
	gcmTagSize          = 16
)

func localChunkAAD(objectKey string, chunkIndex uint64, final bool) []byte {
	f := byte('0')
	if final {
		f = '1'
	}
	return []byte(fmt.Sprintf("kanri:localobj:v1|%s|%d|%c", objectKey, chunkIndex, f))
}

func localDEKAAD(objectKey string) []byte {
	return []byte("kanri:localobj:dek:v1|" + objectKey)
}

// writeEncryptedTempFile streams plaintext from r in fixed 64 KiB AES-256-GCM chunks into tmpPath,
// returning the plaintext SHA-256 ETag, plaintext length, wrapped DEK, and active KEK ID.
func writeEncryptedTempFile(
	ctx context.Context,
	root *os.Root,
	tmpPath, objectKey string,
	r io.Reader,
	maxBytes int64,
	envCipher secrets.EnvelopeCipher,
	rnd io.Reader,
) (etag string, plainSize int64, wrappedDEK string, keyID string, err error) {
	if envCipher == nil || !envCipher.Enabled() {
		return "", 0, "", "", secrets.ErrCipherDisabled
	}
	var dek [32]byte
	if _, err := io.ReadFull(entropy.Reader(rnd), dek[:]); err != nil {
		return "", 0, "", "", err
	}
	wrapped, activeKeyID, err := envCipher.WrapDEK(dek[:], localDEKAAD(objectKey))
	if err != nil {
		return "", 0, "", "", err
	}
	block, err := aes.NewCipher(dek[:])
	if err != nil {
		return "", 0, "", "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", 0, "", "", err
	}

	f, err := root.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err != nil {
		return "", 0, "", "", err
	}
	cleanup := func() {
		_ = f.Close()            // Aborted encrypted temp descriptor closed prior to removal.
		_ = root.Remove(tmpPath) // Aborted encrypted temp file is unreferenced by any committed key.
	}

	hasher := sha256.New()
	buf := make([]byte, defaultEncChunkSize)
	var chunkIdx uint64
	var total int64

	readFullChunk := func() (int, bool, error) {
		filled := 0
		for filled < len(buf) {
			if err := ctx.Err(); err != nil {
				return filled, false, err
			}
			nr, rErr := r.Read(buf[filled:])
			if nr > 0 {
				filled += nr
			}
			if rErr != nil {
				if errors.Is(rErr, io.EOF) {
					return filled, true, nil
				}
				return filled, false, rErr
			}
		}
		return filled, false, nil
	}

	for {
		n, eof, rErr := readFullChunk()
		if rErr != nil {
			cleanup()
			return "", 0, "", "", rErr
		}
		if n == 0 && eof && chunkIdx > 0 {
			break
		}
		total += int64(n)
		if maxBytes > 0 && total > maxBytes {
			cleanup()
			return "", 0, "", "", ErrSizeExceeded
		}
		if n > 0 {
			_, _ = hasher.Write(buf[:n]) // hash.Hash.Write never fails per Go stdlib contract.
		}
		// Peek 1 byte when buffer is full to know accurately whether this chunk is final.
		final := eof
		var peek [1]byte
		hasPeek := false
		if !final {
			pn, pErr := r.Read(peek[:])
			if pn > 0 {
				hasPeek = true
			} else if errors.Is(pErr, io.EOF) {
				final = true
			} else if pErr != nil {
				cleanup()
				return "", 0, "", "", pErr
			}
		}
		nonce, nErr := secrets.DeriveChunkNonce(dek[:], objectKey, chunkIdx)
		if nErr != nil {
			cleanup()
			return "", 0, "", "", nErr
		}
		sealed := gcm.Seal(nil, nonce[:], buf[:n], localChunkAAD(objectKey, chunkIdx, final))
		if _, wErr := f.Write(sealed); wErr != nil {
			cleanup()
			return "", 0, "", "", wErr
		}
		chunkIdx++
		if final {
			break
		}
		if hasPeek {
			// Prepend peeked byte for next chunk read.
			r = io.MultiReader(oneByteReader{b: peek[0]}, r)
		}
	}

	if err := f.Sync(); err != nil {
		cleanup()
		return "", 0, "", "", err
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpPath) // Uncommitted encrypted temp file discarded after close failure.
		return "", 0, "", "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), total, wrapped, activeKeyID, nil
}

type oneByteReader struct {
	b    byte
	done bool
}

func (o oneByteReader) Read(p []byte) (int, error) {
	if o.done || len(p) == 0 {
		return 0, io.EOF
	}
	p[0] = o.b
	return 1, io.EOF
}

// encryptedRangeReadCloser supports O(1) HTTP Byte-Range seeking over chunked AES-256-GCM files.
type encryptedRangeReadCloser struct {
	f           *os.File
	objectKey   string
	dek         []byte
	gcm         cipher.AEAD
	chunkSize   int64
	plainSize   int64
	totalChunks uint64
	curChunk    uint64
	remaining   int64
	buf         []byte
	offset      int
	initialSkip int64
}

func newEncryptedRangeReadCloser(
	f *os.File,
	objectKey string,
	meta objectMetadata,
	envCipher secrets.EnvelopeCipher,
	start, end int64,
) (io.ReadCloser, error) {
	if envCipher == nil || !envCipher.Enabled() {
		return nil, secrets.ErrCipherDisabled
	}
	dek, err := envCipher.UnwrapDEK(meta.WrappedDEK, localDEKAAD(objectKey))
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	chunkSize := int64(meta.ChunkSize)
	if chunkSize <= 0 {
		chunkSize = defaultEncChunkSize
	}
	var totalChunks uint64 = 1
	if meta.Size > 0 {
		totalChunks = uint64((meta.Size + chunkSize - 1) / chunkSize)
	}
	firstChunk := uint64(0)
	initialSkip := int64(0)
	remaining := int64(0)
	if meta.Size > 0 {
		firstChunk = uint64(start / chunkSize)
		initialSkip = start % chunkSize
		remaining = end - start + 1
	}
	cipherStride := chunkSize + gcmTagSize
	if _, err := f.Seek(int64(firstChunk)*cipherStride, io.SeekStart); err != nil {
		return nil, err
	}
	return &encryptedRangeReadCloser{
		f:           f,
		objectKey:   objectKey,
		dek:         dek,
		gcm:         gcm,
		chunkSize:   chunkSize,
		plainSize:   meta.Size,
		totalChunks: totalChunks,
		curChunk:    firstChunk,
		remaining:   remaining,
		initialSkip: initialSkip,
	}, nil
}

func (e *encryptedRangeReadCloser) Read(p []byte) (int, error) {
	if e.remaining <= 0 {
		return 0, io.EOF
	}
	if e.offset >= len(e.buf) {
		if e.curChunk >= e.totalChunks {
			return 0, io.EOF
		}
		isFinal := e.curChunk == e.totalChunks-1
		expectedPlain := e.chunkSize
		if isFinal && e.plainSize > 0 {
			rem := e.plainSize - int64(e.curChunk)*e.chunkSize
			if rem < expectedPlain {
				expectedPlain = rem
			}
		} else if e.plainSize == 0 {
			expectedPlain = 0
		}
		cipherBuf := make([]byte, expectedPlain+gcmTagSize)
		if _, err := io.ReadFull(e.f, cipherBuf); err != nil {
			return 0, fmt.Errorf("read encrypted chunk %d: %w", e.curChunk, err)
		}
		nonce, err := secrets.DeriveChunkNonce(e.dek, e.objectKey, e.curChunk)
		if err != nil {
			return 0, err
		}
		plain, err := e.gcm.Open(nil, nonce[:], cipherBuf, localChunkAAD(e.objectKey, e.curChunk, isFinal))
		if err != nil {
			return 0, secrets.ErrDecryptFailed
		}
		if e.initialSkip > 0 {
			if e.initialSkip > int64(len(plain)) {
				return 0, secrets.ErrInvalidEnvelope
			}
			plain = plain[e.initialSkip:]
			e.initialSkip = 0
		}
		e.buf = plain
		e.offset = 0
		e.curChunk++
	}
	avail := len(e.buf) - e.offset
	toCopy := min(len(p), avail)
	if int64(toCopy) > e.remaining {
		toCopy = int(e.remaining)
	}
	copy(p[:toCopy], e.buf[e.offset:e.offset+toCopy])
	e.offset += toCopy
	e.remaining -= int64(toCopy)
	return toCopy, nil
}

func (e *encryptedRangeReadCloser) Close() error {
	return e.f.Close()
}

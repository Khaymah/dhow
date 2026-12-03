package backup

import (
	"bufio"
	"crypto/cipher"
	"crypto/hmac"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	sealedMax        = ChunkSize + TagSize
	maxProbe         = 4096
	probeSlack       = 16
	headerFormatAt   = len(Magic)
	headerChunkAt    = headerFormatAt + 2
	headerSaltAt     = headerChunkAt + 4
	headerCheckAt    = headerSaltAt + SaltSize
	drainBufferBytes = 64 << 10
)

type Reader struct {
	br       *bufio.Reader
	aead     cipher.AEAD
	header   []byte
	sealed   []byte
	plain    []byte
	counter  uint64
	consumed int64
	expected int64
	done     bool
	err      error
}

func NewReader(r io.Reader, key []byte) (*Reader, error) {
	header := make([]byte, HeaderSize)
	n, err := io.ReadFull(r, header)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read the header: %w", err)
	}
	known := min(n, len(Magic))
	if string(header[:known]) != Magic[:known] || n == 0 {
		return nil, ErrNotBackup
	}
	if n < HeaderSize {
		return nil, ErrTruncated
	}
	if binary.BigEndian.Uint16(header[headerFormatAt:]) != FormatVersion || binary.BigEndian.Uint32(header[headerChunkAt:]) != ChunkSize {
		return nil, ErrUnsupportedFormat
	}
	fileKey, err := deriveFileKey(key, header[headerSaltAt:headerCheckAt])
	if err != nil {
		return nil, err
	}
	defer clear(fileKey)
	if !hmac.Equal(headerCheck(fileKey, header[:prefixSize]), header[prefixSize:]) {
		return nil, ErrWrongKey
	}
	aead, err := newAEAD(fileKey)
	if err != nil {
		return nil, err
	}
	return &Reader{
		br: bufio.NewReaderSize(r, drainBufferBytes), aead: aead, header: header,
		sealed: make([]byte, sealedMax), consumed: int64(HeaderSize),
	}, nil
}

func ExpectedSize(plainBytes int64) int64 {
	chunks := max(1, (plainBytes+ChunkSize-1)/ChunkSize)
	return int64(HeaderSize) + plainBytes + chunks*TagSize
}

func (r *Reader) SetExpectedSize(size int64) { r.expected = size }

func (r *Reader) Read(p []byte) (int, error) {
	for len(r.plain) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		if r.done {
			return 0, io.EOF
		}
		r.err = r.next()
	}
	n := copy(p, r.plain)
	r.plain = r.plain[n:]
	return n, nil
}

func (r *Reader) next() error {
	n, err := io.ReadFull(r.br, r.sealed)
	more := false
	switch {
	case err == nil:
		_, peekErr := r.br.Peek(1)
		if peekErr != nil && !errors.Is(peekErr, io.EOF) {
			return fmt.Errorf("read the backup: %w", peekErr)
		}
		more = peekErr == nil
	case errors.Is(err, io.EOF):
		return ErrTruncated
	case !errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("read the backup: %w", err)
	}
	r.consumed += int64(n)
	sealed := r.sealed[:n]
	plain, openErr := r.aead.Open(nil, nonceFor(r.counter, !more), sealed, r.header)
	if openErr != nil {
		return r.classify(sealed, more)
	}
	if !more && len(plain) == 0 && r.counter > 0 {
		return ErrCorrupt
	}
	r.counter++
	r.plain = plain
	r.done = !more
	return nil
}

func (r *Reader) opens(sealed []byte, index uint64, last bool) bool {
	_, err := r.aead.Open(nil, nonceFor(index, last), sealed, r.header)
	return err == nil
}

func (r *Reader) classify(sealed []byte, more bool) error {
	actual, err := r.totalSize(more)
	if err != nil {
		return err
	}
	index := r.counter
	switch {
	case !more && len(sealed) == sealedMax && r.opens(sealed, index, false):
		return ErrTruncated
	case more && r.opens(sealed, index, true):
		return ErrTrailingData
	case r.movedChunk(sealed, index):
		if r.expected > 0 && actual < r.expected {
			return ErrChunkMissing
		}
		return ErrChunkOrder
	case r.expected > 0 && actual < r.expected:
		return ErrTruncated
	case r.expected > 0 && actual > r.expected:
		return ErrTrailingData
	}
	return ErrCorrupt
}

func (r *Reader) movedChunk(sealed []byte, index uint64) bool {
	limit := index + probeSlack
	if r.expected > 0 {
		limit = uint64((r.expected-int64(HeaderSize))/sealedMax) + 1
	}
	limit = min(limit, maxProbe)
	for j := range limit {
		if j == index {
			continue
		}
		if r.opens(sealed, j, false) || r.opens(sealed, j, true) {
			return true
		}
	}
	return false
}

func (r *Reader) totalSize(more bool) (int64, error) {
	if !more {
		return r.consumed, nil
	}
	rest, err := io.Copy(io.Discard, r.br)
	if err != nil {
		return 0, fmt.Errorf("read the backup: %w", err)
	}
	r.consumed += rest
	return r.consumed, nil
}

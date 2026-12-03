package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	Magic         = "DHOWBAK\x00"
	FormatVersion = 1
	ChunkSize     = 1 << 20
	TagSize       = 16
	KeySize       = 32
	SaltSize      = 16
	CheckSize     = sha256.Size
	HeaderSize    = len(Magic) + 2 + 4 + SaltSize + CheckSize
	nonceSize     = 12
	counterOffset = 3
	lastFlagIndex = nonceSize - 1
	prefixSize    = HeaderSize - CheckSize
	labelFileKey  = "dhow/backup/v1/file-key"
	labelHeader   = "dhow/backup/v1/header"
)

var errWriterClosed = errors.New("write to a closed backup writer")

func deriveFileKey(key, salt []byte) ([]byte, error) {
	if len(key) != KeySize {
		return nil, ErrKeySize
	}
	fileKey, err := hkdf.Key(sha256.New, key, salt, labelFileKey, KeySize)
	if err != nil {
		return nil, fmt.Errorf("derive the file key: %w", err)
	}
	return fileKey, nil
}

func headerCheck(fileKey, prefix []byte) []byte {
	mac := hmac.New(sha256.New, fileKey)
	mac.Write([]byte(labelHeader))
	mac.Write(prefix)
	return mac.Sum(nil)
}

func newAEAD(fileKey []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(fileKey)
	if err != nil {
		return nil, fmt.Errorf("create the cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return aead, nil
}

func nonceFor(counter uint64, last bool) []byte {
	nonce := make([]byte, nonceSize)
	binary.BigEndian.PutUint64(nonce[counterOffset:], counter)
	if last {
		nonce[lastFlagIndex] = 1
	}
	return nonce
}

func buildHeader(key []byte) ([]byte, cipher.AEAD, error) {
	salt := make([]byte, SaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, nil, fmt.Errorf("read the salt: %w", err)
	}
	fileKey, err := deriveFileKey(key, salt)
	if err != nil {
		return nil, nil, err
	}
	defer clear(fileKey)
	header := make([]byte, 0, HeaderSize)
	header = append(header, Magic...)
	header = binary.BigEndian.AppendUint16(header, FormatVersion)
	header = binary.BigEndian.AppendUint32(header, ChunkSize)
	header = append(header, salt...)
	header = append(header, headerCheck(fileKey, header)...)
	aead, err := newAEAD(fileKey)
	if err != nil {
		return nil, nil, err
	}
	return header, aead, nil
}

type Writer struct {
	w       io.Writer
	aead    cipher.AEAD
	header  []byte
	buf     []byte
	out     []byte
	counter uint64
	err     error
	closed  bool
}

func NewWriter(w io.Writer, key []byte) (*Writer, error) {
	header, aead, err := buildHeader(key)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(header); err != nil {
		return nil, fmt.Errorf("write the header: %w", err)
	}
	return &Writer{
		w: w, aead: aead, header: header,
		buf: make([]byte, 0, ChunkSize), out: make([]byte, 0, ChunkSize+TagSize),
	}, nil
}

func (w *Writer) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if w.closed {
		return 0, errWriterClosed
	}
	written := 0
	for len(p) > 0 {
		if len(w.buf) == ChunkSize {
			if err := w.flush(false); err != nil {
				return written, err
			}
		}
		n := copy(w.buf[len(w.buf):ChunkSize], p)
		w.buf = w.buf[:len(w.buf)+n]
		p = p[n:]
		written += n
	}
	return written, nil
}

func (w *Writer) Close() error {
	if w.err != nil {
		return w.err
	}
	if w.closed {
		return nil
	}
	w.closed = true
	return w.flush(true)
}

func (w *Writer) flush(last bool) error {
	sealed := w.aead.Seal(w.out[:0], nonceFor(w.counter, last), w.buf, w.header)
	if _, err := w.w.Write(sealed); err != nil {
		w.err = fmt.Errorf("write a chunk: %w", err)
		return w.err
	}
	w.counter++
	w.buf = w.buf[:0]
	return nil
}

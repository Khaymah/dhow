package auditanchor

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	keys "github.com/Khaymah/dhow/apps/server/internal/Core/Keys"
)

const (
	Purpose       = "audit-anchor/v1"
	formatVersion = byte(1)
	hashBytes     = 32
)

var (
	ErrMissing        = errors.New("the audit anchor carries no MAC")
	ErrKeyUnavailable = errors.New("the key that signed the audit anchor is not in the keyring")
	ErrMismatch       = errors.New("the audit anchor MAC does not match its contents")
	ErrNoKeys         = errors.New("no keyring is available to check audit anchors")
)

type Keys interface {
	Active(ctx context.Context) (int32, error)
	Sign(ctx context.Context, purpose string, msg []byte) (int32, []byte, error)
	Verify(ctx context.Context, version int32, purpose string, msg, mac []byte) error
}

type Anchor struct {
	ChainKey      string
	LastSeq       int64
	LastHash      []byte
	PrunedCount   int64
	PrunedThrough time.Time
}

type Seal struct {
	KeyVersion *int32
	Mac        []byte
}

func Message(a Anchor) []byte {
	out := make([]byte, 0, 1+4+len(a.ChainKey)+8+4+len(a.LastHash)+8+8)
	out = append(out, formatVersion)
	out = appendBytes(out, []byte(a.ChainKey))
	out = binary.BigEndian.AppendUint64(out, uint64(a.LastSeq)) //nolint:gosec // The column is constrained to positive values.
	out = appendBytes(out, a.LastHash)
	out = binary.BigEndian.AppendUint64(out, uint64(a.PrunedCount)) //nolint:gosec // The column is constrained to positive values.
	return binary.BigEndian.AppendUint64(out, uint64(a.PrunedThrough.UTC().UnixMicro()))
}

func appendBytes(out, b []byte) []byte {
	out = binary.BigEndian.AppendUint32(out, uint32(len(b))) //nolint:gosec // Chain keys and hashes are short.
	return append(out, b...)
}

func Sign(ctx context.Context, k Keys, a Anchor) (Seal, error) {
	if k == nil {
		return Seal{}, ErrNoKeys
	}
	if len(a.LastHash) != hashBytes {
		return Seal{}, fmt.Errorf("an audit anchor hash must be %d bytes", hashBytes)
	}
	version, mac, err := k.Sign(ctx, Purpose, Message(a))
	if err != nil {
		return Seal{}, fmt.Errorf("sign the audit anchor: %w", err)
	}
	return Seal{KeyVersion: &version, Mac: mac}, nil
}

func Check(ctx context.Context, k Keys, a Anchor, s Seal) error {
	if k == nil {
		return ErrNoKeys
	}
	if s.KeyVersion == nil || len(s.Mac) != keys.MacBytes {
		return ErrMissing
	}
	err := k.Verify(ctx, *s.KeyVersion, Purpose, Message(a), s.Mac)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, keys.ErrMacKeyUnknown):
		return fmt.Errorf("%w: KEK version %d", ErrKeyUnavailable, *s.KeyVersion)
	case errors.Is(err, keys.ErrMacMismatch):
		return ErrMismatch
	default:
		return err
	}
}

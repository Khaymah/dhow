package tufrepo

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"

	"filippo.io/age"
	"github.com/secure-systems-lab/go-securesystemslib/cjson"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

const (
	MinPassphraseWords = 7
	MinWorkFactor      = 15
	DefaultWorkFactor  = 18
	MaxWorkFactor      = DefaultWorkFactor + 2
	maxSealedKeyBytes  = 4 << 10
)

var (
	ErrPassphrase = errors.New("the passphrase needs at least 7 different words, all from the word list: run keys passphrase to make one")
	ErrKeyFile    = errors.New("the key file is not valid")
)

func GenerateKey() (ed25519.PrivateKey, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate a key: %w", err)
	}
	return priv, nil
}

func EncodeSeed(priv ed25519.PrivateKey) string {
	return hex.EncodeToString(priv.Seed())
}

func ParseSeed(text string) (ed25519.PrivateKey, error) {
	seed, err := hex.DecodeString(strings.TrimSpace(text))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%w: expected %d hex characters", ErrKeyFile, ed25519.SeedSize*2)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

//go:embed wordlist.txt
var wordlistText string

func Words() []string {
	return strings.Fields(wordlistText)
}

func GeneratePassphrase(words int) (string, error) {
	list := Words()
	out := make([]string, 0, words)
	for range words {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(list))))
		if err != nil {
			return "", fmt.Errorf("pick a word: %w", err)
		}
		out = append(out, list[n.Int64()])
	}
	return strings.Join(out, " "), nil
}

func CheckPassphrase(passphrase string) error {
	allowed := make(map[string]bool, len(wordlistText)/6)
	for _, word := range Words() {
		allowed[word] = true
	}
	distinct := map[string]bool{}
	for _, word := range strings.Fields(strings.ToLower(passphrase)) {
		if !allowed[word] {
			return ErrPassphrase
		}
		distinct[word] = true
	}
	if len(distinct) < MinPassphraseWords {
		return ErrPassphrase
	}
	return nil
}

func Seal(priv ed25519.PrivateKey, passphrase string, workFactor int) ([]byte, error) {
	if err := CheckPassphrase(passphrase); err != nil {
		return nil, err
	}
	if workFactor < MinWorkFactor || workFactor > MaxWorkFactor {
		return nil, fmt.Errorf("the scrypt work factor must be between %d and %d", MinWorkFactor, MaxWorkFactor)
	}
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return nil, fmt.Errorf("prepare the passphrase: %w", err)
	}
	recipient.SetWorkFactor(workFactor)
	var out bytes.Buffer
	w, err := age.Encrypt(&out, recipient)
	if err != nil {
		return nil, fmt.Errorf("encrypt the key: %w", err)
	}
	if _, err := io.WriteString(w, EncodeSeed(priv)+"\n"); err != nil {
		return nil, fmt.Errorf("encrypt the key: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("encrypt the key: %w", err)
	}
	return out.Bytes(), nil
}

func Open(sealed []byte, passphrase string) (ed25519.PrivateKey, error) {
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, fmt.Errorf("prepare the passphrase: %w", err)
	}
	identity.SetMaxWorkFactor(MaxWorkFactor)
	r, err := age.Decrypt(bytes.NewReader(sealed), identity)
	if err != nil {
		return nil, fmt.Errorf("%w: the passphrase or the file is wrong", ErrKeyFile)
	}
	text, err := io.ReadAll(io.LimitReader(r, maxSealedKeyBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: the file cannot be read", ErrKeyFile)
	}
	return ParseSeed(string(text))
}

func KeyID(pub ed25519.PublicKey) (string, error) {
	key, err := metadata.KeyFromPublicKey(pub)
	if err != nil {
		return "", fmt.Errorf("describe the public key: %w", err)
	}
	id, err := key.ID()
	if err != nil {
		return "", fmt.Errorf("work out the key id: %w", err)
	}
	return id, nil
}

func signMeta[T metadata.Roles](meta *metadata.Metadata[T], priv ed25519.PrivateKey) error {
	payload, err := cjson.EncodeCanonical(meta.Signed)
	if err != nil {
		return fmt.Errorf("encode the signed part: %w", err)
	}
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return fmt.Errorf("%w: not an ed25519 key", ErrKeyFile)
	}
	id, err := KeyID(pub)
	if err != nil {
		return err
	}
	meta.Signatures = append(meta.Signatures, metadata.Signature{KeyID: id, Signature: ed25519.Sign(priv, payload)})
	return nil
}

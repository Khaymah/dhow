package backup

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"time"
)

const (
	MaxManifestBytes = 1 << 20
	MaxPartBytes     = int64(1) << 44
	MaxKeks          = 1024
	MaxRoots         = 64
	PartDatabase     = "database.pgdump"
	PartConfig       = "config.tar"
	KindDatabase     = "pgdump"
	KindConfig       = "config"
	lengthPrefix     = 4
	maxStringBytes   = 512
)

var (
	rePartName  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	reRootName  = regexp.MustCompile(`^c[0-9]{1,3}$`)
	reHexSha256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Part struct {
	Name   string
	Kind   string
	Size   int64
	Sha256 string
}

type KekCheck struct {
	Version    int32
	State      string
	CheckValue string
}

type ConfigRoot struct {
	Name       string
	SourcePath string
	Directory  bool
}

type Manifest struct {
	FormatVersion int
	DhowVersion   string
	SchemaVersion int64
	SchemaFloor   string
	CreatedAt     time.Time
	Parts         []Part
	Excluded      []string
	Keyring       []KekCheck
	KeyringEntry  string
	ConfigRoots   []ConfigRoot
}

func (m Manifest) Part(name string) (Part, bool) {
	for _, p := range m.Parts {
		if p.Name == name {
			return p, true
		}
	}
	return Part{}, false
}

func (m Manifest) PlainSize(manifestBytes int) int64 {
	total := int64(lengthPrefix + manifestBytes)
	for _, p := range m.Parts {
		total += p.Size
	}
	return total
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrManifest, fmt.Sprintf(format, args...))
}

func (m Manifest) Validate() error {
	if m.FormatVersion != FormatVersion {
		return invalid("format version %d", m.FormatVersion)
	}
	if len(m.DhowVersion) > maxStringBytes || len(m.SchemaFloor) > maxStringBytes || len(m.KeyringEntry) > maxStringBytes {
		return invalid("a text field is too long")
	}
	if m.CreatedAt.IsZero() || m.SchemaVersion < 0 {
		return invalid("the date or the schema version is missing")
	}
	if err := m.requireParts(); err != nil {
		return err
	}
	if err := m.validateParts(); err != nil {
		return err
	}
	if len(m.Keyring) > MaxKeks || len(m.ConfigRoots) > MaxRoots || len(m.Excluded) > MaxRoots {
		return invalid("too many entries")
	}
	for _, k := range m.Keyring {
		if k.Version < 1 || !reHexSha256.MatchString(k.CheckValue) || len(k.State) > maxStringBytes {
			return invalid("a key check value is not valid")
		}
	}
	return m.validateRoots()
}

func (m Manifest) requireParts() error {
	want := []struct{ name, kind string }{{PartDatabase, KindDatabase}, {PartConfig, KindConfig}}
	if len(m.Parts) != len(want) {
		return invalid("a backup holds exactly the parts %s and %s", PartDatabase, PartConfig)
	}
	for i, w := range want {
		if m.Parts[i].Name != w.name || m.Parts[i].Kind != w.kind {
			return invalid("part %d must be %s of kind %s", i+1, w.name, w.kind)
		}
	}
	return nil
}

func (m Manifest) validateParts() error {
	seen := map[string]bool{}
	var total int64
	for _, p := range m.Parts {
		if !rePartName.MatchString(p.Name) || seen[p.Name] || len(p.Kind) > maxStringBytes {
			return invalid("a part name is not valid or repeats")
		}
		seen[p.Name] = true
		if p.Size < 0 || p.Size > MaxPartBytes || !reHexSha256.MatchString(p.Sha256) {
			return invalid("part %s has a bad size or checksum", p.Name)
		}
		total += p.Size
		if total > MaxPartBytes {
			return invalid("the parts are too large")
		}
	}
	return nil
}

func (m Manifest) validateRoots() error {
	seen := map[string]bool{}
	for _, r := range m.ConfigRoots {
		if !reRootName.MatchString(r.Name) || seen[r.Name] {
			return invalid("a config root name is not valid or repeats")
		}
		seen[r.Name] = true
		if !filepath.IsAbs(r.SourcePath) || filepath.Clean(r.SourcePath) != r.SourcePath || len(r.SourcePath) > maxStringBytes {
			return invalid("the source path of %s is not an absolute clean path", r.Name)
		}
	}
	return nil
}

func DescribeFile(open func() (io.ReadCloser, error), name, kind string) (Part, error) {
	rc, err := open()
	if err != nil {
		return Part{}, fmt.Errorf("open part %s: %w", name, err)
	}
	h := sha256.New()
	n, copyErr := io.Copy(h, rc)
	closeErr := rc.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return Part{}, fmt.Errorf("read part %s: %w", name, err)
	}
	return Part{Name: name, Kind: kind, Size: n, Sha256: hex.EncodeToString(h.Sum(nil))}, nil
}

type Open func(p Part) (io.ReadCloser, error)

func Write(w io.Writer, key []byte, m Manifest, open Open) error {
	m.FormatVersion = FormatVersion
	if err := m.Validate(); err != nil {
		return err
	}
	encoded, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode the manifest: %w", err)
	}
	if len(encoded) > MaxManifestBytes {
		return invalid("the manifest is larger than %d bytes", MaxManifestBytes)
	}
	bw, err := NewWriter(w, key)
	if err != nil {
		return err
	}
	prefix := binary.BigEndian.AppendUint32(nil, uint32(len(encoded))) //nolint:gosec // The length was checked against MaxManifestBytes.
	if _, err := bw.Write(append(prefix, encoded...)); err != nil {
		return err
	}
	for _, p := range m.Parts {
		if err := copyPart(bw, p, open); err != nil {
			return err
		}
	}
	return bw.Close()
}

func copyPart(w io.Writer, p Part, open Open) (retErr error) {
	rc, err := open(p)
	if err != nil {
		return fmt.Errorf("open part %s: %w", p.Name, err)
	}
	defer func() { retErr = errors.Join(retErr, rc.Close()) }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), rc)
	if err != nil {
		return fmt.Errorf("write part %s: %w", p.Name, err)
	}
	if n != p.Size || hex.EncodeToString(h.Sum(nil)) != p.Sha256 {
		return fmt.Errorf("%w: %s changed while it was written", ErrPartMismatch, p.Name)
	}
	return nil
}

type Sink func(m Manifest, p Part, r io.Reader) error

func Read(r io.Reader, key []byte, sink Sink) (Manifest, error) {
	br, err := NewReader(r, key)
	if err != nil {
		return Manifest{}, err
	}
	m, err := readManifest(br)
	if err != nil {
		return Manifest{}, err
	}
	for _, p := range m.Parts {
		if err := readPart(br, m, p, sink); err != nil {
			return Manifest{}, err
		}
	}
	var one [1]byte
	if n, err := br.Read(one[:]); n > 0 {
		return Manifest{}, ErrTrailingData
	} else if !errors.Is(err, io.EOF) {
		return Manifest{}, err
	}
	return m, nil
}

func readManifest(br *Reader) (Manifest, error) {
	var prefix [lengthPrefix]byte
	if _, err := io.ReadFull(br, prefix[:]); err != nil {
		return Manifest{}, plainEnded(err)
	}
	size := binary.BigEndian.Uint32(prefix[:])
	if size == 0 || size > MaxManifestBytes {
		return Manifest{}, invalid("the manifest size %d is not valid", size)
	}
	encoded := make([]byte, size)
	if _, err := io.ReadFull(br, encoded); err != nil {
		return Manifest{}, plainEnded(err)
	}
	dec := json.NewDecoder(bytes.NewReader(encoded))
	dec.DisallowUnknownFields()
	var m Manifest
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, invalid("%v", err)
	}
	if dec.More() {
		return Manifest{}, invalid("data after the manifest")
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	br.SetExpectedSize(ExpectedSize(m.PlainSize(int(size))))
	return m, nil
}

func plainEnded(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrTruncated
	}
	return err
}

func readPart(br *Reader, m Manifest, p Part, sink Sink) error {
	h := sha256.New()
	tee := io.TeeReader(io.LimitReader(br, p.Size), h)
	var read int64
	if sink != nil {
		counted := &countingReader{r: tee}
		if err := sink(m, p, counted); err != nil {
			return err
		}
		read = counted.n
	}
	rest, err := io.Copy(io.Discard, tee)
	if err != nil {
		return err
	}
	read += rest
	if read != p.Size {
		return ErrTruncated
	}
	if hex.EncodeToString(h.Sum(nil)) != p.Sha256 {
		return fmt.Errorf("%w: %s", ErrPartMismatch, p.Name)
	}
	return nil
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

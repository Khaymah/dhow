package backup_test

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"

	"github.com/Khaymah/dhow/internal/backup"
)

var fuzzKey = bytes.Repeat([]byte{0x5a, 0xc3, 0x11, 0x7e}, backup.KeySize/4)

func FuzzBackupReader(f *testing.F) {
	good := buildBackup(f, fuzzKey, []byte("PGDMP database"), []byte("config tar bytes"))
	f.Add(good)
	f.Add(good[:backup.HeaderSize])
	f.Add(good[:len(good)-1])
	f.Add(append(append([]byte{}, good...), 0))
	f.Add([]byte(backup.Magic))
	f.Add([]byte{})
	f.Add([]byte("{}"))
	f.Add(binary.BigEndian.AppendUint32(nil, 12))
	f.Fuzz(func(t *testing.T, data []byte) {
		checkRead(t, data)
		var sealed bytes.Buffer
		w, err := backup.NewWriter(&sealed, fuzzKey)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		checkRead(t, sealed.Bytes())
		if len(data) >= 2 && sealed.Len() > backup.HeaderSize {
			cut := backup.HeaderSize + int(binary.BigEndian.Uint16(data))%(sealed.Len()-backup.HeaderSize)
			checkRead(t, sealed.Bytes()[:cut])
		}
	})
}

func checkRead(t *testing.T, data []byte) {
	t.Helper()
	_, err := backup.Read(bytes.NewReader(data), fuzzKey, func(_ backup.Manifest, _ backup.Part, r io.Reader) error {
		_, err := io.Copy(io.Discard, r)
		return err
	})
	if err != nil && backup.CodeOf(err) == "" {
		t.Fatalf("an error without a code for %d bytes: %v", len(data), err)
	}
}

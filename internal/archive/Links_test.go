package archive_test

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	archive "github.com/Khaymah/dhow/internal/archive"
)

var linkTargets = []struct {
	name   string
	link   string
	target string
	safe   bool
}{
	{"a plain name", "d/l", "x", true},
	{"a sibling", "d/l", "../e/x", true},
	{"a dot first", "d/l", "./x", true},
	{"dot dot only at the start", "a/b/l", "../../x", true},
	{"dot dot after a name", "d/l", "x/../y", false},
	{"dot dot after a dot name", "d/l", "./x/../y", false},
	{"dot dot after a name and a double slash", "d/l", "x//../y", false},
	{"dot dot after a name at the end", "d/l", "x/..", false},
	{"dot dot after a name staying inside", "d/e/l", "../x/../y", false},
	{"leaving the release", "d/l", "../../x", false},
	{"an absolute target", "d/l", "/etc", false},
	{"an empty target", "d/l", "", false},
	{"a newline", "d/l", "x\ny", false},
	{"a bell", "d/l", "x\x07", false},
	{"a zero width character", "d/l", "x\u200by", false},
}

func TestSafeLinkSaysWhatTheThreeSurfacesDo(t *testing.T) {
	for _, c := range linkTargets {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.safe, archive.SafeLink(c.link, c.target))
		})
	}
}

func TestWalkUnpackAndPackAgreeOnEveryLinkTarget(t *testing.T) {
	for _, c := range linkTargets {
		t.Run(c.name, func(t *testing.T) {
			if c.target == "" {
				t.Skip("the filesystem cannot hold an empty link")
			}
			data := craft(t, tarEntry{name: c.link, typeflag: tar.TypeSymlink, link: c.target})

			_, _, walkErr := walk(t, data, archive.Limits{})
			unpackErr := archive.Unpack(bytes.NewReader(data), t.TempDir(), archive.Limits{})
			dir := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.Dir(c.link)), 0o755))
			require.NoError(t, os.Symlink(c.target, filepath.Join(dir, c.link)))
			var packed bytes.Buffer
			packErr := archive.Pack(dir, []string{filepath.Dir(c.link)}, &packed)

			if c.safe {
				assert.NoError(t, walkErr)
				assert.NoError(t, unpackErr)
				assert.NoError(t, packErr)
				return
			}
			assert.ErrorIs(t, walkErr, archive.ErrUnsafe)
			assert.ErrorIs(t, unpackErr, archive.ErrUnsafe)
			assert.ErrorIs(t, packErr, archive.ErrUnsupported)
		})
	}
}

func TestUnpackLeavesNothingWhenALinkTargetIsRefused(t *testing.T) {
	dst := t.TempDir()
	data := craft(t,
		tarEntry{name: "d/", typeflag: tar.TypeDir},
		tarEntry{name: "d/l", typeflag: tar.TypeSymlink, link: "x/../y"},
	)
	require.ErrorIs(t, archive.Unpack(bytes.NewReader(data), dst, archive.Limits{}), archive.ErrUnsafe)
	_, err := os.Lstat(filepath.Join(dst, "d", "l"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

package updater

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/Khaymah/dhow/internal/archive"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

const (
	MaxBinaryBytes   = 512 << 20
	archiveExtraSize = 1 << 20
	archiveMaxItems  = 16
	ServerComponent  = "server"
	ServerBinaryName = "dhow-server"
	archiveSuffix    = ".tar.gz"
	osLinux          = "linux"
	osAny            = "any"
	archAny          = "any"
)

var elfMagic = []byte{0x7f, 'E', 'L', 'F'}

func selectArtifact(rel updatefeed.Release, arch string) (updatefeed.Artifact, error) {
	var found []updatefeed.Artifact
	for _, a := range rel.Artifacts {
		if a.Component == ServerComponent && slices.Contains([]string{osLinux, osAny}, a.Os) &&
			slices.Contains([]string{arch, archAny}, a.Arch) && strings.HasSuffix(a.Name, archiveSuffix) {
			found = append(found, a)
		}
	}
	if len(found) != 1 {
		return updatefeed.Artifact{}, fail(CodeNoArtifact, "the release lists %d server archives for linux %s; exactly one is needed", len(found), arch)
	}
	if found[0].Size > MaxBinaryBytes {
		return updatefeed.Artifact{}, fail(CodeArtifactBad, "the archive is %d bytes, above the limit of %d", found[0].Size, MaxBinaryBytes)
	}
	return found[0], nil
}

func extractBinary(data []byte) ([]byte, error) {
	var binary []byte
	limits := archive.Limits{MaxEntries: archiveMaxItems, MaxBytes: MaxBinaryBytes + archiveExtraSize}
	_, err := archive.Walk(bytes.NewReader(data), limits, func(e archive.Entry, body io.Reader) error {
		if e.Name != ServerBinaryName {
			return nil
		}
		if e.Kind != archive.KindFile || e.Size > MaxBinaryBytes || binary != nil {
			return errors.New("the server binary entry is not a single regular file within the size limit")
		}
		content, err := io.ReadAll(body)
		binary = content
		return err
	})
	if err != nil {
		return nil, fail(CodeArtifactBad, "the archive is not safe to read: %w", err)
	}
	if !bytes.HasPrefix(binary, elfMagic) {
		return nil, fail(CodeArtifactBad, "the archive has no %s that is an executable", ServerBinaryName)
	}
	return binary, nil
}

func versionNewer(candidate, installed string) (bool, error) {
	c, err := updatefeed.CompareVersions(candidate, installed)
	if err != nil {
		return false, fmt.Errorf("compare versions: %w", err)
	}
	return c > 0, nil
}

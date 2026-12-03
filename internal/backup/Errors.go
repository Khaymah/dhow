package backup

import "errors"

var (
	ErrNotBackup         = errors.New("the file is not a dhow backup")
	ErrUnsupportedFormat = errors.New("the backup uses a format this binary does not know")
	ErrKeySize           = errors.New("the backup key must be 32 bytes")
	ErrWrongKey          = errors.New("the backup key does not match this file, or the header of the file is damaged")
	ErrCorrupt           = errors.New("a chunk of the backup was changed")
	ErrTruncated         = errors.New("the backup ends before it should")
	ErrChunkMissing      = errors.New("a chunk of the backup is missing")
	ErrChunkOrder        = errors.New("the chunks of the backup were moved")
	ErrTrailingData      = errors.New("the backup has data after its last chunk")
	ErrManifest          = errors.New("the manifest of the backup is not valid")
	ErrPartMismatch      = errors.New("a part of the backup does not match its checksum")
	ErrKeyFile           = errors.New("the backup key file is not usable")
)

const (
	CodeNotBackup         = "BACKUP_NOT_A_BACKUP"
	CodeUnsupportedFormat = "BACKUP_FORMAT_UNSUPPORTED"
	CodeWrongKey          = "BACKUP_WRONG_KEY"
	CodeCorrupt           = "BACKUP_CORRUPT"
	CodeTruncated         = "BACKUP_TRUNCATED"
	CodeChunkMissing      = "BACKUP_CHUNK_MISSING"
	CodeChunkOrder        = "BACKUP_CHUNK_ORDER"
	CodeTrailingData      = "BACKUP_TRAILING_DATA"
	CodeManifest          = "BACKUP_MANIFEST_INVALID"
	CodePartMismatch      = "BACKUP_PART_MISMATCH"
	CodeKeyFile           = "BACKUP_KEY_FILE_INVALID"
)

var codes = []struct {
	err  error
	code string
}{
	{ErrNotBackup, CodeNotBackup},
	{ErrUnsupportedFormat, CodeUnsupportedFormat},
	{ErrWrongKey, CodeWrongKey},
	{ErrCorrupt, CodeCorrupt},
	{ErrTruncated, CodeTruncated},
	{ErrChunkMissing, CodeChunkMissing},
	{ErrChunkOrder, CodeChunkOrder},
	{ErrTrailingData, CodeTrailingData},
	{ErrManifest, CodeManifest},
	{ErrPartMismatch, CodePartMismatch},
	{ErrKeySize, CodeKeyFile},
	{ErrKeyFile, CodeKeyFile},
}

func CodeOf(err error) string {
	for _, c := range codes {
		if errors.Is(err, c.err) {
			return c.code
		}
	}
	return ""
}

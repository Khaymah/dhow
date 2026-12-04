package updater

const (
	PathRequest         = "/var/lib/dhow/update/request.json"
	PathStatus          = "/var/lib/dhow/update/status.json"
	PathStateDir        = "/var/lib/dhow-update"
	PathLock            = "/var/lib/dhow-update/lock"
	PathStage           = "/var/lib/dhow-update/stage"
	PathPrevious        = "/var/lib/dhow-update/previous"
	PathBackups         = "/var/lib/dhow-update/backups/pre-update"
	PathInstalledBinary = "/usr/local/bin/dhow-server"
	ServiceUser         = "dhow"
	RootUID             = 0
)

func IsDeferred(err error) bool {
	switch CodeOf(err) {
	case CodeBusy, CodeWindowNotOpen:
		return true
	}
	return false
}

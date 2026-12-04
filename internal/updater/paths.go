package updater

const (
	PathRequestDir      = "/var/lib/dhow/update"
	PathDryRun          = "/var/lib/dhow-dryrun"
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
	case CodeBusy, CodeWindowNotOpen, CodePaced:
		return true
	}
	return false
}

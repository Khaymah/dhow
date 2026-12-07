package output

type Key string

const (
	KeyUsage          Key = "usage"
	KeyHint           Key = "hint"
	KeyUnknownCommand Key = "unknown.command"
	KeyUnknownOption  Key = "unknown.option"
	KeyOptionValue    Key = "option.value"
	KeyFormatInvalid  Key = "format.invalid"
	KeyLangInvalid    Key = "lang.invalid"
	KeyTooManyPaths   Key = "too.many.paths"
	KeyFileNotFound   Key = "file.not.found"
	KeyFileNotRegular Key = "file.not.regular"
	KeyFileSymlink    Key = "file.symlink"
	KeyFileNoAccess   Key = "file.no.access"
	KeyFileUnreadable Key = "file.unreadable"
	KeyValid          Key = "valid"
	KeyValidWarnings  Key = "valid.warnings"
	KeyInvalid        Key = "invalid"
	KeySeverityError  Key = "severity.error"
	KeySeverityWarn   Key = "severity.warning"
	KeyAt             Key = "at"

	KeyMigrateCurrent     Key = "migrate.current"
	KeyMigrateNeeded      Key = "migrate.needed"
	KeyMigrateUnsupported Key = "migrate.unsupported"
	KeyMigrateInvalid     Key = "migrate.invalid"
	KeyMigrateNoWrite     Key = "migrate.no.write"
	KeyMigrateUnknownOpt  Key = "migrate.unknown.option"
	KeyMigrateOptionValue Key = "migrate.option.value"
	KeyMigrateTooMany     Key = "migrate.too.many.paths"
)

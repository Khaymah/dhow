package installer

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loopbackURL(role string) *regexp.Regexp {
	return regexp.MustCompile(strings.Join([]string{"^postgres://", role, ":", "[0-9a-f]{48}", `@127\.0\.0\.1:5432/dhow\?sslmode=require\n$`}, ""))
}

func unitSection(unit, key string) string {
	for _, line := range strings.Split(unit, "\n") {
		if value, ok := strings.CutPrefix(line, key+"="); ok {
			return value
		}
	}
	return ""
}

func TestEmbeddedUpdateUnitsMatchTheDeployFiles(t *testing.T) {
	for embedded, path := range map[string]string{
		string(UpdateServiceFile): "deploy/systemd/dhow-update.service",
		string(UpdatePathFile):    "deploy/systemd/dhow-update.path",
		string(UpdateTimerFile):   "deploy/systemd/dhow-update.timer",
		string(UpdateRecoverFile): "deploy/systemd/dhow-update-recover.service",
	} {
		want, err := os.ReadFile(repoRoot + path)
		require.NoError(t, err)
		assert.Equal(t, string(want), embedded, "Assets/ and %s drifted apart; copy the deploy file into Assets/", path)
	}
}

func TestTheServerUnitCannotWriteTheBinaryOrTheUnitDirectory(t *testing.T) {
	unit := string(UnitFile)
	assert.Equal(t, "strict", unitSection(unit, "ProtectSystem"))
	assert.Equal(t, "/usr/local/bin /etc/systemd", unitSection(unit, "ReadOnlyPaths"))
	assert.Empty(t, unitSection(unit, "ReadWritePaths"), "no path is opened for writing outside StateDirectory")
	assert.Equal(t, "dhow dhow/blobs dhow/update", unitSection(unit, "StateDirectory"))
	assert.Equal(t, ServiceUser, unitSection(unit, "User"))
	assert.Empty(t, unitSection(unit, "CapabilityBoundingSet"), "no capability, so no write through CAP_DAC_OVERRIDE")
	assert.Equal(t, "yes", unitSection(unit, "NoNewPrivileges"))
	assert.Equal(t, "yes", unitSection(unit, "ProtectHome"))
	assert.Equal(t, "yes", unitSection(unit, "PrivateUsers"))
	assert.NotContains(t, unit, "dhow-update", "the server unit knows nothing of the helper")
}

func TestTheServerUnitStaysStoppedWhileAnUpdateNeedsTheOperator(t *testing.T) {
	unit := string(UnitFile)
	assert.Equal(t, "+/usr/local/bin/dhow-server update gate", unitSection(unit, "ExecStartPre"), "the gate runs as root, outside the sandbox")
	assert.Contains(t, strings.Fields(unitSection(unit, "RestartPreventExitStatus")), "78", "systemd must not restart the server after the gate refuses")
	assert.NotContains(t, unitSection(unit, "ReadWritePaths"), "/usr/local/bin")
	assert.NotContains(t, unitSection(unit, "ReadWritePaths"), "/etc/systemd")
}

func TestTheUpdateHelperUnitIsHardenedAndOpensOnlyWhatTheSwapNeeds(t *testing.T) {
	for name, unit := range map[string]string{"dhow-update.service": string(UpdateServiceFile), "dhow-update-recover.service": string(UpdateRecoverFile)} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, "oneshot", unitSection(unit, "Type"))
			assert.Equal(t, "root", unitSection(unit, "User"))
			assert.Equal(t, "strict", unitSection(unit, "ProtectSystem"))
			assert.Equal(t, "/usr/local/bin -/var/lib/dhow/update -/var/lib/dhow-dryrun -/etc/motd.d", unitSection(unit, "ReadWritePaths"))
			assert.Equal(t, "dhow-update dhow-update/backups", unitSection(unit, "StateDirectory"))
			assert.Equal(t, "0700", unitSection(unit, "StateDirectoryMode"))
			assert.Equal(t, "CAP_CHOWN CAP_DAC_OVERRIDE CAP_FOWNER CAP_SETUID CAP_SETGID CAP_SYS_PTRACE", unitSection(unit, "CapabilityBoundingSet"))
			assert.Empty(t, unitSection(unit, "AmbientCapabilities"))
			assert.Equal(t, "AF_INET AF_INET6 AF_UNIX", unitSection(unit, "RestrictAddressFamilies"))
			assert.Equal(t, "@system-service", unitSection(unit, "SystemCallFilter"))
			for _, want := range []string{
				"ProtectHome=yes\n", "PrivateTmp=yes\n", "PrivateDevices=yes\n", "ProtectKernelTunables=yes\n",
				"ProtectKernelModules=yes\n", "ProtectControlGroups=yes\n", "RestrictNamespaces=yes\n", "RestrictSUIDSGID=yes\n",
				"LockPersonality=yes\n", "MemoryDenyWriteExecute=yes\n", "ProcSubset=pid\n", "UMask=0077\n",
				"LoadCredential=dhow-backup-key:" + BackupKeyPath + "\n",
				"LoadCredential=dhow-database-url:" + UpdateDatabaseURLPath + "\n",
				"LoadCredential=dhow-update-admin-url:" + UpdateAdminURLPath + "\n",
				"EnvironmentFile=" + EnvFilePath + "\n", "Environment=DHOW_KEYRING_FILE=" + KeyringPath + "\n",
			} {
				assert.Contains(t, unit, want)
			}
			assert.NotContains(t, unit, "PrivateUsers", "the helper changes owners and switches users, which a private user namespace forbids")
			assert.NotContains(t, unit, "/etc/systemd/system", "the helper never writes a unit file")
			assert.NotContains(t, unit, "ReadWritePaths=/etc/dhow", "the helper never writes the configuration")
		})
	}
}

func TestOnlyTheApplyUnitLeavesNoNewPrivilegesOffForTheDryRun(t *testing.T) {
	assert.Equal(t, "no", unitSection(string(UpdateServiceFile), "NoNewPrivileges"), "with no_new_privs and a seccomp filter the kernel refuses the dry run exec as dhow")
	assert.Equal(t, "@system-service", unitSection(string(UpdateServiceFile), "SystemCallFilter"), "the syscall filter stays on")
	assert.Equal(t, "yes", unitSection(string(UpdateRecoverFile), "NoNewPrivileges"), "recover never switches users")
	assert.Equal(t, "yes", unitSection(string(BackupUnitFile), "NoNewPrivileges"))
	assert.Equal(t, "yes", unitSection(string(UnitFile), "NoNewPrivileges"))
}

func TestTheUpdateUnitsAreWiredToTheRequestFileAndTheBoot(t *testing.T) {
	service, path, timer, recover := string(UpdateServiceFile), string(UpdatePathFile), string(UpdateTimerFile), string(UpdateRecoverFile)
	assert.Equal(t, BinaryPath+" update apply", unitSection(service, "ExecStart"))
	assert.Equal(t, UpdateRequestDir+"/request.json", unitSection(path, "PathChanged"))
	assert.Equal(t, "dhow-update.service", unitSection(path, "Unit"))
	assert.Empty(t, unitSection(path, "PathExists"), "PathExists would start the helper again and again while a request waits for its window")
	assert.Equal(t, "1min", unitSection(path, "TriggerLimitIntervalSec"), "an explicit trigger limit, so a request.json loop cannot use the default")
	assert.Equal(t, "10", unitSection(path, "TriggerLimitBurst"))
	assert.Equal(t, "-/usr/bin/systemctl --no-block start dhow-update.path", unitSection(service, "ExecStopPost"), "every run, also a refused one, re-arms a path unit that hit its limit")
	assert.Equal(t, "0", unitSection(service, "StartLimitIntervalSec"), "the pace of the helper itself is kept by its own gap between requests")
	assert.Equal(t, "dhow-update.service", unitSection(timer, "Unit"))
	assert.NotEmpty(t, unitSection(timer, "OnUnitInactiveSec"))
	assert.Equal(t, BinaryPath+" update recover --no-start", unitSection(recover, "ExecStart"))
	assert.Equal(t, "dhow.service", unitSection(recover, "Before"))
	assert.Equal(t, "yes", unitSection(recover, "RemainAfterExit"))
	assert.Equal(t, "multi-user.target", unitSection(recover, "WantedBy"))
	assert.Equal(t, "timers.target", unitSection(timer, "WantedBy"))
}

func TestInstallCreatesTheUpdateFoldersUnitsAndAccess(t *testing.T) {
	f, out := installedHost(t)
	for path, perm := range map[string]uint32{
		UpdateServicePath: 0o644, UpdatePathPath: 0o644, UpdateTimerPath: 0o644, UpdateRecoverPath: 0o644,
		UpdateDatabaseURLPath: 0o600, UpdateAdminURLPath: 0o600,
	} {
		require.True(t, f.has(path), path)
		assert.Equal(t, perm, uint32(f.files[path].mode.Perm), path)
	}
	for path, owner := range map[string]string{UpdateStateDir: "", UpdateRequestDir: ServiceUser, UpdateDryRunDir: "", MotdDir: ""} {
		require.True(t, f.has(path), path)
		assert.Equal(t, owner, f.files[path].mode.Owner, path)
	}
	assert.Equal(t, uint32(0o700), uint32(f.files[UpdateStateDir].mode.Perm), "the helper's state is closed to everyone but root")
	assert.Equal(t, uint32(0o700), uint32(f.files[UpdateRequestDir].mode.Perm))
	assert.Equal(t, uint32(0o755), uint32(f.files[UpdateDryRunDir].mode.Perm), "root owns the dry run directory, so dhow cannot swap the binary the helper starts")
	assert.Equal(t, string(UpdateServiceFile), f.content(UpdateServicePath))
	for _, want := range []string{
		"systemctl daemon-reload", "systemctl enable dhow-update.path dhow-update.timer dhow-update-recover.service",
		"systemctl start dhow-update.path dhow-update.timer dhow-update-recover.service",
	} {
		assert.True(t, f.ran(want), want)
	}
	assert.Regexp(t, loopbackURL("dhow"), f.content(UpdateDatabaseURLPath),
		"root cannot use the peer socket as the role dhow, so the helper connects over the loopback address")
	assert.Regexp(t, loopbackURL(UpdaterRole), f.content(UpdateAdminURLPath))
	password := passwordFromURL(f.content(UpdateAdminURLPath))
	assert.NotContains(t, out.String(), password)
	for _, c := range f.commands {
		assert.NotContains(t, c, password, "the password never reaches a command line")
	}
	assert.True(t, f.ran("runuser -u postgres"), "the role is created through psql")
	script := strings.Join(f.stdins, "\n")
	assert.Contains(t, script, "ALTER ROLE dhow_updater WITH LOGIN NOSUPERUSER CREATEDB NOCREATEROLE NOREPLICATION PASSWORD :'verifier'")
	assert.Contains(t, script, "GRANT dhow TO dhow_updater")
	assert.NotContains(t, script, password)
}

const updaterProbePrefix = "/usr/lib/postgresql/18/bin/psql -X -q -v ON_ERROR_STOP=1 -h 127.0.0.1 -p 5432 -U dhow_updater"

func TestInstallProvesTheUpdaterRoleReachesPostgresOverEncryptedLoopback(t *testing.T) {
	f, _ := installedHost(t)
	assert.True(t, f.ran(updaterProbePrefix))
	for _, c := range f.commands {
		assert.NotContains(t, c, passwordFromURL(f.content(UpdateAdminURLPath)), "the probe takes the password from its environment")
	}
}

func TestInstallStopsWithAClearMessageWhenPostgresRefusesTheUpdaterOverTLS(t *testing.T) {
	f := liveHost(debianHost())
	f.put("/root/answers.yaml", ciAnswers, 0o600)
	f.fail[updaterProbePrefix] = true
	app, out := newApp(f, "")
	err := app.Install(context.Background(), InstallOptions{Answers: "/root/answers.yaml", Yes: true})
	require.Error(t, err)
	assert.Contains(t, err.Error()+out.String(), "hostssl line for the role dhow_updater")
}

func TestDoctorFailsWhenTheUpdaterRoleCannotConnectOverTLS(t *testing.T) {
	f := liveHost(debianHost())
	f.put(UpdateAdminURLPath, updaterURL("0123456789abcdef")+"\n", 0o600)
	d := doctorFor(f, Answers{})
	assert.Equal(t, SeverityOK, d.updaterTLS(context.Background()).Severity)
	f.fail[updaterProbePrefix] = true
	finding := d.updaterTLS(context.Background())
	assert.Equal(t, SeverityFail, finding.Severity)
	assert.Contains(t, finding.Advice, "hostssl")
}

func TestTheUpdateAccessForAnExistingDatabaseReusesItsAddress(t *testing.T) {
	assert.Equal(t, "postgres://dhow:pw@127.0.0.1:5432/dhow?sslmode=require",
		tcpDatabaseURL("postgres://dhow:pw@/dhow?host=/var/run/postgresql&port=5432&sslmode=require"))
	assert.Equal(t, "postgres://dhow:pw@db.internal:5432/dhow?sslmode=verify-full",
		tcpDatabaseURL("postgres://dhow:pw@db.internal:5432/dhow?sslmode=verify-full"), "a network address is kept as it is")
}

func TestUninstallRemovesTheUpdateUnitsAndDisablesThem(t *testing.T) {
	f, _ := installedHost(t)
	app, out := newApp(f, "")
	require.NoError(t, app.Uninstall(context.Background(), UninstallOptions{Yes: true}), out.String())
	for _, path := range []string{UpdateServicePath, UpdatePathPath, UpdateTimerPath, UpdateRecoverPath} {
		assert.False(t, f.has(path), path)
	}
	assert.True(t, f.ran("systemctl disable --now dhow-update.path dhow-update.timer dhow-update-recover.service"))
}

func TestTheRootUnitsThatRunPgDumpKeepHomeOutOfTheProtectedRoot(t *testing.T) {
	for name, unit := range map[string]string{
		"dhow-backup.service":         string(BackupUnitFile),
		"dhow-update.service":         string(UpdateServiceFile),
		"dhow-update-recover.service": string(UpdateRecoverFile),
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, "yes", unitSection(unit, "ProtectHome"))
			assert.Equal(t, "HOME=/var/lib/dhow-update", unitSection(unit, "Environment"), "libpq reads ~/.postgresql over TLS, and /root is unreadable under ProtectHome")
			assert.Equal(t, "/var/lib/dhow-update", unitSection(unit, "WorkingDirectory"))
		})
	}
}

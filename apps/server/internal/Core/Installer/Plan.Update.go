package installer

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	engine "github.com/Khaymah/dhow/internal/installer"
)

const (
	updaterRoleQ = `SELECT 'CREATE ROLE dhow_updater LOGIN' WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'dhow_updater')\gexec
ALTER ROLE dhow_updater WITH LOGIN NOSUPERUSER CREATEDB NOCREATEROLE NOREPLICATION PASSWORD :'verifier';
GRANT dhow TO dhow_updater;
`
	updaterRoleExistsQ = "SELECT 1 FROM pg_roles WHERE rolname = 'dhow_updater'"
)

var (
	modeServiceDir  = FileMode{Perm: 0o700, Owner: ServiceUser, Group: ServiceUser}
	updateUnitFiles = []struct {
		path string
		data func() []byte
	}{
		{UpdateServicePath, func() []byte { return UpdateServiceFile }},
		{UpdatePathPath, func() []byte { return UpdatePathFile }},
		{UpdateTimerPath, func() []byte { return UpdateTimerFile }},
		{UpdateRecoverPath, func() []byte { return UpdateRecoverFile }},
	}
	updateEnabled = []string{UpdateServiceName + ".path", UpdateServiceName + ".timer", UpdateRecoverName + ".service"}
)

func (b *Builder) updateSteps() []Step {
	return []Step{b.updateAccessStep(), b.updateDirsStep(), b.updateUnitsStep(), b.updateEnableStep()}
}

func tcpDatabaseURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return strings.TrimSpace(raw)
	}
	query := u.Query()
	host := query.Get("host")
	if !strings.HasPrefix(host, "/") {
		return strings.TrimSpace(raw)
	}
	port := query.Get("port")
	if port == "" {
		port = strconv.Itoa(postgresPort)
	}
	query.Del("host")
	query.Del("port")
	u.Host = net.JoinHostPort(updaterPostgresHost, port)
	u.RawQuery = query.Encode()
	return u.String()
}

func updaterURL(password string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(UpdaterRole, password),
		Host:     net.JoinHostPort(updaterPostgresHost, strconv.Itoa(postgresPort)),
		Path:     "/" + DatabaseName,
		RawQuery: "sslmode=require",
	}
	return u.String()
}

func (b *Builder) liveDatabaseURL() string {
	if existing := strings.TrimSpace(string(b.readExisting(DatabaseURLPath))); existing != "" {
		return existing
	}
	return b.A.DatabaseURL()
}

func updaterProbe(d Distro, password string) Command {
	return Command{
		Name: postgresBin(d, "psql"), Dir: "/",
		Args: []string{"-X", "-q", "-v", "ON_ERROR_STOP=1", "-h", updaterPostgresHost, "-p", strconv.Itoa(postgresPort), "-U", UpdaterRole, "-d", DatabaseName, "-c", "SELECT 1"},
		Env:  []string{"PGPASSWORD=" + password, "PGSSLMODE=require", "PGCONNECT_TIMEOUT=10"},
	}
}

func (b *Builder) updaterRoleExists(ctx context.Context) bool {
	out, err := b.Sys.Run(ctx, asPostgres(b.Det.Distro, "", "-tA", "-c", updaterRoleExistsQ))
	return err == nil && strings.TrimSpace(string(out.Stdout)) == "1"
}

func (b *Builder) updateAccessStep() Step {
	var wrote []string
	write := func(path string, data string) error {
		if err := b.Sys.WriteFile(path, []byte(data+"\n"), modeRootPrivate); err != nil {
			return err
		}
		wrote = append(wrote, path)
		return nil
	}
	return Step{
		Title: b.M.T(KeyStepUpdateAccess),
		Files: []string{UpdateDatabaseURLPath, UpdateAdminURLPath},
		Done: func(ctx context.Context) (bool, error) {
			if !exists(b.Sys, UpdateDatabaseURLPath) || !exists(b.Sys, UpdateAdminURLPath) {
				return false, nil
			}
			return b.A.Database.Mode != DatabaseInstall || b.updaterRoleExists(ctx), nil
		},
		Apply: func(ctx context.Context) error {
			live := tcpDatabaseURL(b.liveDatabaseURL())
			if err := write(UpdateDatabaseURLPath, live); err != nil {
				return err
			}
			if b.A.Database.Mode != DatabaseInstall {
				return write(UpdateAdminURLPath, live)
			}
			password := passwordFromURL(string(b.readExisting(UpdateAdminURLPath)))
			if password == "" {
				pw, err := RandomHex(DBPasswordBytes)
				if err != nil {
					return err
				}
				password = pw
			}
			verifier, err := ScramVerifier(password)
			if err != nil {
				return err
			}
			if _, err := run(ctx, b.Sys, asPostgres(b.Det.Distro, "\\set verifier '"+verifier+"'\n"+updaterRoleQ)); err != nil {
				return err
			}
			if err := write(UpdateAdminURLPath, updaterURL(password)); err != nil {
				return err
			}
			if _, err := run(ctx, b.Sys, updaterProbe(b.Det.Distro, password)); err != nil {
				return fmt.Errorf("%s %s: %w", b.M.T(KeyCheckUpdaterTLS), b.M.T(KeyAdviceUpdaterTLS), err)
			}
			return nil
		},
		Undo: func(context.Context) error {
			var errs []error
			for _, path := range wrote {
				errs = append(errs, b.Sys.Remove(path))
			}
			return errors.Join(errs...)
		},
	}
}

func (b *Builder) updateDirsStep() Step {
	dirs := []struct {
		path string
		mode FileMode
	}{
		{UpdateStateDir, modeRootDir}, {UpdateRequestDir, modeServiceDir}, {UpdateDryRunDir, modeServiceDir}, {MotdDir, modePublicDir},
	}
	var steps []Step
	for _, d := range dirs {
		steps = append(steps, DirStep(b.Sys, b.M.T(KeyStepUpdateDirs), d.path, d.mode))
	}
	files := make([]string, 0, len(dirs))
	for _, s := range steps {
		files = append(files, s.Files...)
	}
	return Step{
		Title: b.M.T(KeyStepUpdateDirs),
		Files: files,
		Done: func(ctx context.Context) (bool, error) {
			for _, s := range steps {
				done, err := s.Done(ctx)
				if err != nil || !done {
					return false, err
				}
			}
			return true, nil
		},
		Apply: func(ctx context.Context) error {
			for _, s := range steps {
				if done, err := s.Done(ctx); err != nil || done {
					if err != nil {
						return err
					}
					continue
				}
				if err := s.Apply(ctx); err != nil {
					return err
				}
			}
			return nil
		},
		Undo: func(ctx context.Context) error {
			var errs []error
			for i := len(steps) - 1; i >= 0; i-- {
				errs = append(errs, steps[i].Undo(ctx))
			}
			return errors.Join(errs...)
		},
	}
}

func (b *Builder) updateUnitFiles() []fileSpec {
	files := make([]fileSpec, 0, len(updateUnitFiles))
	for _, f := range updateUnitFiles {
		files = append(files, fileSpec{Path: f.path, Data: f.data(), Mode: modeRootPublic})
	}
	return files
}

func (b *Builder) updateUnitsStep() Step {
	files := b.updateUnitFiles()
	s := b.ConfigStep(b.M.T(KeyStepUpdateUnits), files, []Command{Cmd("systemctl", "daemon-reload")},
		func(context.Context) (bool, error) { return b.filesMatch(files) })
	undo := s.Undo
	s.Undo = func(ctx context.Context) error {
		err := undo(ctx)
		_, rerr := b.Sys.Run(ctx, Cmd("systemctl", "daemon-reload"))
		return errors.Join(err, rerr)
	}
	return s
}

func (b *Builder) updateEnableStep() Step {
	enable := Cmd("systemctl", append([]string{"enable"}, updateEnabled...)...)
	start := Cmd("systemctl", "start", UpdateServiceName+".path", UpdateServiceName+".timer", UpdateRecoverName+".service")
	disable := Cmd("systemctl", append([]string{"disable", "--now"}, updateEnabled...)...)
	return Step{
		Title:    b.M.T(KeyStepUpdateEnable),
		Commands: []string{enable.String(), start.String()},
		Done: func(ctx context.Context) (bool, error) {
			for _, name := range updateEnabled {
				if !succeeds(ctx, b.Sys, Cmd("systemctl", "is-enabled", "--quiet", name)) {
					return false, nil
				}
			}
			return succeeds(ctx, b.Sys, Cmd("systemctl", "is-active", "--quiet", UpdateServiceName+".path")) &&
				succeeds(ctx, b.Sys, Cmd("systemctl", "is-active", "--quiet", UpdateServiceName+".timer")), nil
		},
		Apply: func(ctx context.Context) error {
			if _, err := run(ctx, b.Sys, enable); err != nil {
				return err
			}
			_, err := run(ctx, b.Sys, start)
			return err
		},
		Undo: func(ctx context.Context) error {
			_, err := run(ctx, b.Sys, disable)
			return err
		},
	}
}

func updateUnitsOffSteps(sys System, m Messages) []Step {
	paths := []string{UpdatePathPath, UpdateTimerPath, UpdateServicePath, UpdateRecoverPath, MotdDir + "/50-dhow-update"}
	present := false
	for _, p := range paths {
		present = present || exists(sys, p)
	}
	if !present {
		return nil
	}
	disable := Cmd("systemctl", append([]string{"disable", "--now"}, updateEnabled...)...)
	reload := Cmd("systemctl", "daemon-reload")
	step := engine.RemoveStep(sys, m.T(KeyStepUpdateOff), paths...)
	remove := step.Apply
	step.Commands = []string{disable.String(), reload.String()}
	step.Apply = func(ctx context.Context) error {
		if err := errors.Join(runIf(ctx, sys, exists(sys, UpdatePathPath) || exists(sys, UpdateTimerPath) || exists(sys, UpdateRecoverPath), disable), remove(ctx)); err != nil {
			return err
		}
		_, err := run(ctx, sys, reload)
		return err
	}
	return []Step{step}
}

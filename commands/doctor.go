package commands

import (
	"context"
	"flag"
	"os"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/storage"

	"app/doctor"
	"app/health"
	"app/internal/backup"
	"app/services"
)

// Doctor checks a production configuration without changing anything
// (docs/how-to/deploy.md). Its flags are read by bootstrap too: the
// environment comes from --env-file before the app is built.
type Doctor struct {
	envFile string
	offline bool
}

func (*Doctor) Name() string { return doctor.Command }
func (*Doctor) Description() string {
	return "Check the production configuration: settings, and (unless --offline) the database and storage"
}

func (d *Doctor) Flags(flags *flag.FlagSet) {
	flags.StringVar(&d.envFile, "env-file", "", "Read the settings from this file instead of .env (the process environment still wins)")
	flags.BoolVar(&d.offline, "offline", false, "Only check the settings; don't ask the database or the storage")
}

func (d *Doctor) Run(ctx context.Context, c *console.Console) error {
	findings := Diagnose(ctx, d.offline)
	for _, f := range findings {
		if f.Problem {
			c.Error(f.Text)
		} else {
			c.Warn(f.Text)
		}
	}
	if n := doctor.Problems(findings); n > 0 {
		word := "problems"
		if n == 1 {
			word = "problem"
		}
		c.Errorf("%d %s: fix them before this configuration goes live.", n, word)
		return console.Exit(1)
	}
	c.Success("The configuration is ready for production.")

	return nil
}

// Diagnose runs every check of app:doctor: the app's start-up checks, the
// settings, and unless offline the database and the storage.
func Diagnose(ctx context.Context, offline bool) []doctor.Finding {
	var findings []doctor.Finding
	for _, err := range unjoin(doctor.Boot()) {
		findings = append(findings, doctor.Finding{Problem: true, Text: strings.TrimPrefix(err.Error(), "config: ")})
	}
	env := doctor.Env()
	if env == nil {
		env = config.NewEnv(environ())
	}
	cfg := config.From(ctx)
	svc := services.From(ctx)
	disks := map[string]string{
		"raw article pages": svc.RawHTML.Disk,
		"data exports":      svc.Exports.Disk,
	}
	findings = append(findings, doctor.Static(doctor.Settings{
		Env:              env,
		Config:           cfg,
		MissingMailHooks: services.MissingMailHooks(env, cfg.Mail),
		Backups:          svc.Backups.Configured(),
		RestoreTest:      svc.Backups.IdentityFile != "",
		Disks:            disks,
	})...)
	if offline {
		return findings
	}

	probes := []doctor.Probe{{Name: "the database", Check: health.Ready}}
	seen := map[string]bool{}
	for _, disk := range []string{svc.RawHTML.Disk, svc.Exports.Disk, svc.Backups.Disk} {
		if disk == "" || seen[disk] {
			continue
		}
		seen[disk] = true
		probes = append(probes, doctor.Probe{Name: "the storage disk " + disk, Check: func(ctx context.Context) error {
			// A read: whether an object that never exists does.
			_, err := storage.Use(disk).Exists(ctx, "doctor/never-written")
			return err
		}})
	}
	if file := svc.Backups.IdentityFile; file != "" && svc.Backups.Configured() {
		probes = append(probes, doctor.Probe{Name: "BACKUP_AGE_IDENTITY_FILE", Check: func(context.Context) error {
			f, err := os.Open(file)
			if err != nil {
				return err
			}
			defer f.Close()
			return backup.CheckKey(f, svc.Backups.Recipients)
		}})
	}

	return append(findings, doctor.Online(ctx, probes)...)
}

func unjoin(err error) []error {
	if err == nil {
		return nil
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, e := range joined.Unwrap() {
			out = append(out, unjoin(e)...)
		}
		return out
	}

	return []error{err}
}

func environ() map[string]string {
	vars := map[string]string{}
	for _, pair := range os.Environ() {
		if name, value, ok := strings.Cut(pair, "="); ok {
			vars[name] = value
		}
	}

	return vars
}

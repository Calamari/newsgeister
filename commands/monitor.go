package commands

import (
	"context"

	"go.laravel.com/console"

	"app/monitoring"
)

// MonitorCheck emails the admins the /admin warnings that started or
// cleared since it last ran (docs/how-to/monitoring.md).
type MonitorCheck struct{}

func (*MonitorCheck) Name() string { return "monitor:check" }
func (*MonitorCheck) Description() string {
	return "Email the admins the /admin warnings that started or cleared (each at most once an hour)"
}

func (*MonitorCheck) Run(ctx context.Context, c *console.Console) error {
	res, err := monitoring.Check(ctx)
	if err != nil {
		return err
	}
	c.Infof("%d warnings; emailed %d started and %d cleared.", res.Active, res.Started, res.Cleared)

	return nil
}

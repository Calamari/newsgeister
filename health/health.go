// Package health says whether this process can serve: the database
// answers, and every migration the binary knows has run. /ready asks it
// (handlers/readiness), and so does app:doctor.
package health

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/db"

	"app/database/migrations"
)

// Timeout bounds one check: a database that doesn't answer in time isn't
// ready.
const Timeout = 2 * time.Second

// Ready returns why the app isn't ready, or nil.
func Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	pending, err := Pending(ctx)
	if err != nil {
		return fmt.Errorf("health: the database: %w", err)
	}
	if len(pending) > 0 {
		return fmt.Errorf("health: %d migrations haven't run, the first is %s", len(pending), pending[0])
	}

	return nil
}

// Pending lists the migrations the binary knows that haven't run, in
// order.
func Pending(ctx context.Context) ([]string, error) {
	names, err := db.Select[string](ctx, `select migration from migrations`)
	if err != nil {
		return nil, err
	}
	ran := map[string]bool{}
	for _, name := range names {
		ran[name] = true
	}
	var pending []string
	for _, m := range migrations.All {
		if !ran[m.Name] {
			pending = append(pending, m.Name)
		}
	}

	return pending, nil
}

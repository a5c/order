// Package kopia reserves the Kopia engine. Snapshot returns ErrNotImplemented.
package kopia

import (
	"context"

	"github.com/a5c/order/internal/engine"
)

// Engine is the future Kopia adapter.
type Engine struct{}

func (Engine) Name() string { return "kopia" }

func (Engine) Snapshot(context.Context, engine.DatasetRef) (engine.Snapshot, error) {
	return engine.Snapshot{}, engine.ErrNotImplemented
}

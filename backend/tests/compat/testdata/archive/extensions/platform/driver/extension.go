package driver

import (
	"context"
	"example.test/independent/trace"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type Job interface{ Check(context.Context) error }

func Register(out spi.UnitSink, job Job) error {
	return out.Add(host.Unit{ID: "platform.driver", Start: func(_ context.Context, r host.ResourceScope, tasks host.TaskScope) error {
		trace.Emit("acquire", "platform.driver", "job")
		if err := r.Defer("job", func(context.Context) error { trace.Emit("release", "platform.driver", "job"); return nil }); err != nil {
			return err
		}
		return host.Once(tasks, "verify", true, func(ctx context.Context) error {
			return job.Check(operation.With(ctx, operation.Info{Owner: "archive-task", Name: "verify"}))
		})
	}})
}

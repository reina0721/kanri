// An independent command whose only application dependency is kernel.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type report struct {
	Ready, Released        bool
	Owner, Digest, Failure string
}

func verify(input, expected string) (report, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := make(chan struct{})
	output := make(chan report, 1)
	released := false
	unit := host.Unit{ID: "archive.digest", Start: func(_ context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
		if err := resources.Defer("input", func(context.Context) error { released = true; return nil }); err != nil {
			return err
		}
		return tasks.Go("check", true, func(task context.Context) error {
			select {
			case <-start:
			case <-task.Done():
				return nil
			}
			op := operation.With(task, operation.Info{Owner: "archive", Name: "digest"})
			info, _ := operation.From(op)
			digest := sha256.Sum256([]byte(input))
			r := report{Owner: info.Owner, Digest: hex.EncodeToString(digest[:])}
			if r.Digest != expected {
				r.Failure = "checksum mismatch"
				output <- r
				return errors.New(r.Failure)
			}
			output <- r
			<-task.Done()
			return nil
		})
	}}
	app, err := host.New(host.Plan{Units: []host.Unit{unit}}, host.Options{})
	if err != nil {
		return report{}, err
	}
	if err = app.Start(ctx); err != nil {
		return report{}, err
	}
	ready := app.Ready()
	close(start)
	var r report
	select {
	case r = <-output:
	case <-ctx.Done():
		return report{}, errors.Join(ctx.Err(), app.Stop(ctx))
	}
	var cause error
	if r.Failure != "" {
		cause = app.Wait(ctx)
	}
	err = errors.Join(cause, app.Stop(ctx))
	r.Ready, r.Released = ready, released
	return r, err
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: checksum INPUT HEXDIGEST")
		os.Exit(2)
	}
	result, err := verify(os.Args[1], os.Args[2])
	if encodeErr := json.NewEncoder(os.Stdout).Encode(result); encodeErr != nil {
		panic(encodeErr)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

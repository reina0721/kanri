package files

import (
	"context"
	"errors"
	"io"
	"os"

	"example.test/independent/trace"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type Source struct{ file *os.File }

func Load(_ context.Context, section config.Section) (string, error) {
	trace.Emit("load", "system.files", "ARCHIVE_FILE")
	path, _ := section.Lookup("ARCHIVE_FILE")
	if path == "" {
		return "", errors.New("missing archive file")
	}
	return path, nil
}
func Register(out spi.UnitSink, path string) (*Source, error) {
	s := &Source{}
	err := out.Add(host.Unit{ID: "system.files", Init: func(_ context.Context, resources host.ResourceScope, _ host.TaskScope) error {
		trace.Emit("open", "system.files", "input")
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		if err := resources.Defer("input", func(context.Context) error { trace.Emit("release", "system.files", "input"); return file.Close() }); err != nil {
			file.Close()
			return err
		}
		s.file = file
		return nil
	}})
	return s, err
}
func (s *Source) Next(ctx context.Context) ([]byte, error) {
	info, ok := operation.From(ctx)
	if !ok || info.Name != "verify" {
		return nil, errors.New("input lost operation context")
	}
	trace.Emit("read", info.Owner, info.Name)
	return io.ReadAll(s.file)
}

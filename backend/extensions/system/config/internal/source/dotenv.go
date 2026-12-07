package source

import (
	"context"
	"errors"
	"os"
	"runtime"

	"github.com/joho/godotenv"
)

func Read(ctx context.Context) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := godotenv.Read(".env")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("unable to read .env")
	}
	return merge(file, os.Environ(), runtime.GOOS == "windows"), nil
}

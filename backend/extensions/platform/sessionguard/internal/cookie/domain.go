package cookie

import (
	"context"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

func Domain(ctx context.Context, section configport.Section) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	mode, _ := section.Lookup("SERVER_ENV")
	if mode == "" || mode == "dev" {
		return "", nil
	}
	name, _ := section.Lookup("SERVER_ROOT_URL")
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), ".")), nil
}

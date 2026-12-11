package envelope

import (
	"context"
	"io"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

type Settings struct {
	MasterKey    string
	PreviousKeys string
}

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	master, _ := s.Lookup("KANRI_ENCRYPTION_MASTER_KEY")
	prev, _ := s.Lookup("KANRI_ENCRYPTION_PREVIOUS_KEYS")
	return Settings{
		MasterKey:    strings.TrimSpace(master),
		PreviousKeys: strings.TrimSpace(prev),
	}, nil
}

func Build(cfg Settings, rnd io.Reader) (secrets.EnvelopeCipher, error) {
	if cfg.MasterKey == "" {
		return secrets.NewKeyringCipher(nil, nil, "none", rnd), nil
	}
	active, err := secrets.ParseKeyEntry(cfg.MasterKey, "k1")
	if err != nil {
		return nil, err
	}
	var previous []secrets.KeyEntry
	if cfg.PreviousKeys != "" {
		for idx, raw := range strings.Split(cfg.PreviousKeys, ",") {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			entry, parseErr := secrets.ParseKeyEntry(raw, "prev"+string(rune('1'+idx%9)))
			if parseErr != nil {
				return nil, parseErr
			}
			previous = append(previous, entry)
		}
	}
	return secrets.NewKeyringCipher(&active, previous, "env", rnd), nil
}

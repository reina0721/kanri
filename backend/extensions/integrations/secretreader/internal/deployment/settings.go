package deployment

import (
	"context"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

type Config struct {
	Region, KeyID, KeySecret string
	Resources                map[string]string
	Budget                   dependency.Policy
}

func Load(ctx context.Context, s configport.Section) (Config, error) {
	if err := ctx.Err(); err != nil {
		return Config{}, err
	}
	region, _ := s.Lookup("SECRET_LOCATION")
	id, _ := s.Lookup("SECRET_ACCESS_ID")
	secret, _ := s.Lookup("SECRET_ACCESS_KEY")
	resources, err := ResourceBindings(s)
	if err != nil {
		return Config{}, err
	}
	budget, err := dependency.LoadPolicy(s, "SECRET_READ_DEPENDENCY_POLICY")
	if err != nil {
		return Config{}, err
	}
	return Config{Region: region, KeyID: id, KeySecret: secret, Resources: resources, Budget: budget}, ctx.Err()
}

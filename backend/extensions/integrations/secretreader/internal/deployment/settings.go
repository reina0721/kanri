package deployment

import (
	"context"
	"strconv"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

type Config struct {
	Provider, Region, KeyID, KeySecret string
	Endpoint, Namespace, AuthToken     string
	MountPath                          string
	KVVersion                          int
	Resources                          map[string]string
	Budget                             dependency.Policy
}

func Load(ctx context.Context, s configport.Section) (Config, error) {
	if err := ctx.Err(); err != nil {
		return Config{}, err
	}
	provider, _ := s.Lookup("SECRET_PROVIDER")
	region, _ := s.Lookup("SECRET_LOCATION")
	id, _ := s.Lookup("SECRET_ACCESS_ID")
	secret, _ := s.Lookup("SECRET_ACCESS_KEY")
	endpoint, _ := s.Lookup("SECRET_ENDPOINT")
	namespace, _ := s.Lookup("SECRET_NAMESPACE")
	authToken, _ := s.Lookup("SECRET_AUTH_TOKEN")
	mountPath, _ := s.Lookup("SECRET_MOUNT_PATH")
	kvVersion := 2
	if rawKV, ok := s.Lookup("SECRET_KV_VERSION"); ok && strings.TrimSpace(rawKV) != "" {
		v, err := strconv.Atoi(strings.TrimSpace(rawKV))
		if err != nil || (v != 1 && v != 2) {
			return Config{}, configport.InvalidField(s, "SECRET_KV_VERSION")
		}
		kvVersion = v
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider != "" {
		switch provider {
		case "aws", "vault", "azure", "gcp", "k8s":
		default:
			return Config{}, configport.InvalidField(s, "SECRET_PROVIDER")
		}
	}
	resources, err := ResourceBindings(s)
	if err != nil {
		return Config{}, err
	}
	budget, err := dependency.LoadPolicy(s, "SECRET_READ_DEPENDENCY_POLICY")
	if err != nil {
		return Config{}, err
	}
	return Config{
		Provider:  provider,
		Region:    strings.TrimSpace(region),
		KeyID:     strings.TrimSpace(id),
		KeySecret: strings.TrimSpace(secret),
		Endpoint:  strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		Namespace: strings.TrimSpace(namespace),
		AuthToken: strings.TrimSpace(authToken),
		MountPath: strings.TrimSpace(mountPath),
		KVVersion: kvVersion,
		Resources: resources,
		Budget:    budget,
	}, ctx.Err()
}

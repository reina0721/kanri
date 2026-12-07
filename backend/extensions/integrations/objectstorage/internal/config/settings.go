package config

import (
	"context"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
)

const (
	DriverLocal = "local"
	DriverS3    = "s3"
)

type Settings struct {
	Driver          string
	Endpoint        string
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	PathStyle       bool
	LocalRoot       string
	PublicBaseURL   string
	SigningSecret   string
	Budget          dependency.Policy
}

func Load(ctx context.Context, s configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}

	driverRaw, _ := s.Lookup("OBJECT_STORAGE_DRIVER")
	driver := strings.ToLower(strings.TrimSpace(driverRaw))
	if driver == "" {
		driver = DriverLocal
	}
	if driver != DriverLocal && driver != DriverS3 {
		return Settings{}, configport.InvalidField(s, "OBJECT_STORAGE_DRIVER")
	}

	endpoint, _ := s.Lookup("OBJECT_STORAGE_ENDPOINT")
	endpoint = strings.TrimSpace(endpoint)
	if endpoint != "" && !validHTTPURL(endpoint) {
		return Settings{}, configport.InvalidField(s, "OBJECT_STORAGE_ENDPOINT")
	}

	bucket, _ := s.Lookup("OBJECT_STORAGE_BUCKET")
	bucket = strings.TrimSpace(bucket)

	region, _ := s.Lookup("OBJECT_STORAGE_REGION")
	region = strings.TrimSpace(region)

	accessKeyID, _ := s.Lookup("OBJECT_STORAGE_ACCESS_KEY_ID")
	accessKeyID = strings.TrimSpace(accessKeyID)

	secretAccessKey, _ := s.Lookup("OBJECT_STORAGE_SECRET_ACCESS_KEY")
	secretAccessKey = strings.TrimSpace(secretAccessKey)

	var pathStyle bool
	if rawPathStyle, ok := s.Lookup("OBJECT_STORAGE_PATH_STYLE"); ok && strings.TrimSpace(rawPathStyle) != "" {
		parsed, err := strconv.ParseBool(strings.TrimSpace(rawPathStyle))
		if err != nil {
			return Settings{}, configport.InvalidField(s, "OBJECT_STORAGE_PATH_STYLE")
		}
		pathStyle = parsed
	}

	localRoot, _ := s.Lookup("OBJECT_STORAGE_LOCAL_ROOT")
	localRoot = strings.TrimSpace(localRoot)
	if localRoot != "" {
		if strings.ContainsRune(localRoot, '\x00') {
			return Settings{}, configport.InvalidField(s, "OBJECT_STORAGE_LOCAL_ROOT")
		}
		localRoot = filepath.Clean(localRoot)
	}

	publicBaseURL, _ := s.Lookup("OBJECT_STORAGE_PUBLIC_BASE_URL")
	publicBaseURL = strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	if publicBaseURL != "" && !validHTTPURL(publicBaseURL) {
		return Settings{}, configport.InvalidField(s, "OBJECT_STORAGE_PUBLIC_BASE_URL")
	}

	signingSecret, _ := s.Lookup("OBJECT_STORAGE_SIGNING_SECRET")
	signingSecret = strings.TrimSpace(signingSecret)

	budget, err := dependency.LoadPolicy(s, "OBJECT_STORAGE_DEPENDENCY_POLICY")
	if err != nil {
		return Settings{}, err
	}

	return Settings{
		Driver:          driver,
		Endpoint:        endpoint,
		Bucket:          bucket,
		Region:          region,
		AccessKeyID:     accessKeyID,
		SecretAccessKey: secretAccessKey,
		PathStyle:       pathStyle,
		LocalRoot:       localRoot,
		PublicBaseURL:   publicBaseURL,
		SigningSecret:   signingSecret,
		Budget:          budget,
	}, ctx.Err()
}

func validHTTPURL(raw string) bool {
	if strings.ContainsAny(raw, " \\\r\n\t#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

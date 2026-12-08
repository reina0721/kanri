// Package client owns the Secrets Manager protocol and explicit credentials.
package client

import (
	"context"
	"net/http"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

type secretReader interface {
	GetSecretValue(context.Context, *secretsmanager.GetSecretValueInput, ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
}

type secretDescriber interface {
	DescribeSecret(context.Context, *secretsmanager.DescribeSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.DescribeSecretOutput, error)
}

type Client struct{ reader secretReader }

func New(region, keyID, keySecret string, borrowed *http.Client) Client {
	if region == "" || keyID == "" || keySecret == "" || borrowed == nil {
		return Client{}
	}
	// The SDK chooses and signs the endpoint. Its HTTP client must not replay
	// signed headers, the secret identifier or cookies at a redirect target.
	httpClient := &http.Client{
		Transport: borrowed.Transport,
		Timeout:   borrowed.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return Client{reader: secretsmanager.NewFromConfig(aws.Config{
		Region: region, Credentials: aws.NewCredentialsCache(credentials.NewStaticCredentialsProvider(keyID, keySecret, "")), HTTPClient: httpClient,
	})}
}
func (c Client) Configured() bool { return c.reader != nil }

// GetString distinguishes an absent SecretString from an upstream failure.
func (c Client) GetString(ctx context.Context, name string) (string, bool, error) {
	out, err := c.reader.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: aws.String(name)})
	if err != nil || out == nil || out.SecretString == nil {
		return "", false, err
	}
	return *out.SecretString, true, nil
}

// Describe inspects rotation and version metadata via AWS Secrets Manager DescribeSecret.
func (c Client) Describe(ctx context.Context, logical, physical string) (secrets.ResourceStatus, error) {
	st := secrets.ResourceStatus{
		Resource: logical,
		Bound:    physical != "",
		Status:   "healthy",
	}
	describer, ok := c.reader.(secretDescriber)
	if !ok {
		return st, nil
	}
	out, err := describer.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: aws.String(physical)})
	if err != nil {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, err
	}
	if out == nil {
		return st, nil
	}
	if out.RotationEnabled != nil {
		st.RotationEnabled = *out.RotationEnabled
	}
	if out.LastRotatedDate != nil {
		t := out.LastRotatedDate.UTC()
		st.LastRotatedAt = &t
	}
	if out.NextRotationDate != nil {
		t := out.NextRotationDate.UTC()
		st.NextRotationAt = &t
	}
	if out.LastChangedDate != nil {
		t := out.LastChangedDate.UTC()
		st.LastChangedAt = &t
	}
	if out.CreatedDate != nil {
		t := out.CreatedDate.UTC()
		st.CreatedAt = &t
	}
	st.VersionCount = len(out.VersionIdsToStages)
	for ver, stages := range out.VersionIdsToStages {
		if slices.Contains(stages, "AWSCURRENT") {
			st.CurrentVersion = ver
			break
		}
	}
	return st, nil
}

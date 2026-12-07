package client

import (
	"context"
	"errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"testing"
)

type stubSecretReader func(context.Context, *secretsmanager.GetSecretValueInput) (*secretsmanager.GetSecretValueOutput, error)

func (f stubSecretReader) GetSecretValue(ctx context.Context, input *secretsmanager.GetSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	return f(ctx, input)
}

func TestGetValue(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fault := errors.New("upstream error")
	for _, tc := range []struct {
		name    string
		out     *secretsmanager.GetSecretValueOutput
		err     error
		want    string
		present bool
	}{
		{"absent", nil, nil, "", false}, {"binary", &secretsmanager.GetSecretValueOutput{SecretBinary: []byte("private-value")}, nil, "", false},
		{"empty string", &secretsmanager.GetSecretValueOutput{SecretString: aws.String("")}, nil, "", true}, {"object", &secretsmanager.GetSecretValueOutput{SecretString: aws.String("{}")}, nil, "{}", true}, {"failure", nil, fault, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := Client{stubSecretReader(func(got context.Context, input *secretsmanager.GetSecretValueInput) (*secretsmanager.GetSecretValueOutput, error) {
				calls++
				if got != ctx || aws.ToString(input.SecretId) != "staging" {
					t.Fatal("lost context or secret name")
				}
				return tc.out, tc.err
			})}
			v, ok, err := c.GetString(ctx, "staging")
			if calls != 1 || ok != tc.present || v != tc.want || err != tc.err {
				t.Fatal("wrong GetSecretValue result")
			}
		})
	}
}

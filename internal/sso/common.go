package sso

import (
	"context"
	"fmt"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

func NewAwsConfig(ctx context.Context, creds *aws.Credentials, opts ...func(*config.LoadOptions) error) (aws.Config, error) {
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		fmt.Printf("unable to load SDK config, %v\n", err)
		return aws.Config{}, err
	}

	if creds != nil {
		cfg.Credentials = credentials.NewStaticCredentialsProvider(
			creds.AccessKeyID,
			creds.SecretAccessKey,
			creds.SessionToken,
		)
	}

	return cfg, nil
}

// GetProfile returns a profile from the AWS config files.
func (p *Login) GetProfile(profile string) (*awsprofile.Profile, error) {
	cfg, err := p.loadedConfig()
	if err != nil {
		return nil, err
	}
	return cfg.Profile(profile)
}

// GetProfileFromID returns the first profile, by name, for an account ID.
func (p *Login) GetProfileFromID(id string) (*awsprofile.Profile, error) {
	cfg, err := p.loadedConfig()
	if err != nil {
		return nil, err
	}
	return cfg.ProfileForAccount(id)
}

func (p *Login) PrintCredentials(creds *aws.Credentials) {
	fmt.Printf(
		"export AWS_ACCESS_KEY_ID='%s'\n"+
			"export AWS_SECRET_ACCESS_KEY='%s'\n"+
			"export AWS_SESSION_TOKEN='%s'\n"+
			"export AWS_SECURITY_TOKEN='%s'\n"+
			"export AWS_EXPIRES='%s'\n",
		creds.AccessKeyID,
		creds.SecretAccessKey,
		creds.SessionToken,
		creds.SessionToken,
		creds.Expires.String(),
	)
}

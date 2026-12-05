package sso

import (
	"bufio"
	"context"
	"fmt"
	"os"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
	"github.com/AndreZiviani/aws-fuzzy/internal/tracing"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/common-fate/clio"
	opentracing "github.com/opentracing/opentracing-go"
)

func NewLogin(profile, token string, ask, verbose, url, noCache bool) *Login {
	return &Login{
		Profile: profile,
		MFATOTP: token,
		Ask:     ask,
		Verbose: verbose,
		Url:     url,
		NoCache: noCache,
	}
}

// LoadProfiles reads the AWS config files. Errors are reported by the
// methods that need the profiles.
func (p *Login) LoadProfiles() {
	p.config, p.configErr = awsprofile.Load()
}

func (p *Login) loadedConfig() (*awsprofile.Config, error) {
	if p.config == nil && p.configErr == nil {
		p.LoadProfiles()
	}
	return p.config, p.configErr
}

func (p *Login) Execute(ctx context.Context) error {
	closer, err := tracing.InitTracing()
	if err != nil {
		return fmt.Errorf("failed to initialize tracing, %s", err)
	}
	defer func() { _ = closer.Close() }()

	tracer := opentracing.GlobalTracer()
	spanSso, ctx := opentracing.StartSpanFromContextWithTracer(ctx, tracer, "ssologincmd")
	defer spanSso.Finish()

	if p.Verbose {
		clio.SetLevelFromString("debug")
	}

	creds, err := p.GetCredentials(ctx)
	if err != nil {
		return err
	}

	p.PrintCredentials(creds)
	return nil
}

// AskAuth asks before fetching new credentials when --ask is set, and exits
// when the answer is not yes.
func (p *Login) AskAuth() {
	if !p.Ask {
		return
	}
	fmt.Fprintf(os.Stderr, "Authenticate again? (y/N) ")

	reader := bufio.NewReader(os.Stdin)
	text, _ := reader.ReadString('\n')

	if len(text) == 0 || (text[0] != 'y' && text[0] != 'Y') {
		os.Exit(0)
	}
}

func (p *Login) resolver() (*awsprofile.Resolver, error) {
	r, err := awsprofile.NewResolver(p.Url)
	if err != nil {
		return nil, err
	}
	r.NoCache = p.NoCache
	r.MFAToken = p.MFATOTP
	r.OnCacheMiss = func() {
		p.AskAuth()
		clio.Infof("Could not find cached credentials, refreshing...")
	}
	if p.config != nil {
		r.SetConfig(p.config)
	}
	return r, nil
}

// GetCredentials returns credentials for p.Profile, or for p.SSO when it is
// set, from the keychain cache when they are still valid.
func (p *Login) GetCredentials(ctx context.Context) (*aws.Credentials, error) {
	span, ctx := opentracing.StartSpanFromContext(ctx, "ssorolecreds")
	defer span.Finish()

	r, err := p.resolver()
	if err != nil {
		return nil, err
	}

	var creds aws.Credentials
	if p.SSO.Complete() {
		creds, err = r.SSOCredentials(ctx, p.SSO)
	} else {
		creds, err = r.ProfileCredentials(ctx, p.Profile)
	}
	if err != nil {
		return nil, err
	}
	return &creds, nil
}

package awsprofile

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/AndreZiviani/aws-fuzzy/internal/securestorage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/sso/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	ststypes "github.com/aws/aws-sdk-go-v2/service/sts/types"
	"github.com/common-fate/clio"
)

const (
	// assumeRoleDuration is the lifetime requested for assumed roles.
	assumeRoleDuration = time.Hour
	// maxChainDepth bounds source_profile and alias chains.
	maxChainDepth = 10
	// stsFallbackRegion is used for STS when no region is configured.
	stsFallbackRegion = "us-east-1"
)

// CredentialCache caches temporary credentials in the keychain.
type CredentialCache interface {
	Get(key string) (aws.Credentials, bool)
	Store(key string, c aws.Credentials) error
	Clear(key string) error
}

// Resolver turns profiles and SSO targets into AWS credentials.
type Resolver struct {
	Tokens *TokenManager
	Cache  CredentialCache
	// NoCache ignores and replaces cached role credentials.
	NoCache bool
	// MFAToken, when set, answers the first MFA prompt.
	MFAToken string
	// OnCacheMiss, when set, runs before credentials are fetched from AWS.
	OnCacheMiss func()
	// MFAInput and MFAOutput default to stdin and stderr.
	MFAInput  io.Reader
	MFAOutput io.Writer

	cfg *Config
}

// NewResolver returns a Resolver backed by the keychain. printOnly makes SSO
// logins print the URL instead of opening a browser.
func NewResolver(printOnly bool) (*Resolver, error) {
	tm, err := NewTokenManager(printOnly)
	if err != nil {
		return nil, err
	}
	return &Resolver{Tokens: tm, Cache: securestorage.NewSecureCredentialsStorage()}, nil
}

// SetConfig makes the resolver use an already loaded config.
func (r *Resolver) SetConfig(cfg *Config) { r.cfg = cfg }

// Config loads the AWS config files on first use.
func (r *Resolver) Config() (*Config, error) {
	if r.cfg == nil {
		cfg, err := Load()
		if err != nil {
			return nil, err
		}
		r.cfg = cfg
	}
	return r.cfg, nil
}

// cached returns cached credentials for key unless NoCache is set, in which
// case the entry is dropped.
func (r *Resolver) cached(key string) (aws.Credentials, bool) {
	if r.NoCache {
		_ = r.Cache.Clear(key)
		return aws.Credentials{}, false
	}
	return r.Cache.Get(key)
}

func (r *Resolver) store(key string, c aws.Credentials) {
	// long-term keys already live in the credentials file
	if !c.CanExpire {
		return
	}
	if err := r.Cache.Store(key, c); err != nil {
		clio.Debugf("caching credentials: %s", err.Error())
	}
}

func (r *Resolver) cacheMiss() {
	if r.OnCacheMiss != nil {
		r.OnCacheMiss()
		r.OnCacheMiss = nil
	}
}

// SSOCredentials returns role credentials for an IAM Identity Center target.
// A cache hit needs neither the config file nor the network.
func (r *Resolver) SSOCredentials(ctx context.Context, t SSOTarget) (aws.Credentials, error) {
	key := securestorage.SSORoleKey(t.Session, t.Account, t.Role)
	if c, ok := r.cached(key); ok {
		return c, nil
	}
	r.cacheMiss()

	cfg, err := r.Config()
	if err != nil {
		return aws.Credentials{}, err
	}
	s, err := cfg.Session(t.Session)
	if err != nil {
		return aws.Credentials{}, err
	}
	token, err := r.Tokens.Token(ctx, s)
	if err != nil {
		return aws.Credentials{}, err
	}

	client := sso.NewFromConfig(aws.Config{Region: s.Region})
	res, err := client.GetRoleCredentials(ctx, &sso.GetRoleCredentialsInput{
		AccessToken: &token.AccessToken,
		AccountId:   &t.Account,
		RoleName:    &t.Role,
	})
	if err != nil {
		var unauthorised *ssotypes.UnauthorizedException
		if errors.As(err, &unauthorised) {
			// the token may have been revoked: drop it so the next attempt logs in
			r.Tokens.Invalidate(t.Session)
		}
		return aws.Credentials{}, err
	}
	rc := res.RoleCredentials
	creds := aws.Credentials{
		AccessKeyID:     aws.ToString(rc.AccessKeyId),
		SecretAccessKey: aws.ToString(rc.SecretAccessKey),
		SessionToken:    aws.ToString(rc.SessionToken),
		CanExpire:       true,
		Expires:         time.UnixMilli(rc.Expiration),
	}
	r.store(key, creds)
	return creds, nil
}

// ProfileCredentials returns credentials for a named profile.
func (r *Resolver) ProfileCredentials(ctx context.Context, name string) (aws.Credentials, error) {
	return r.profileCredentials(ctx, name, 0)
}

func (r *Resolver) profileCredentials(ctx context.Context, name string, depth int) (aws.Credentials, error) {
	if depth > maxChainDepth {
		return aws.Credentials{}, fmt.Errorf("profile %s: alias chain is too deep or cyclic", name)
	}
	cfg, err := r.Config()
	if err != nil {
		return aws.Credentials{}, err
	}
	p, err := cfg.Profile(name)
	if err != nil {
		return aws.Credentials{}, err
	}
	switch p.Kind {
	case KindSSO:
		return r.SSOCredentials(ctx, p.SSO)
	case KindAlias:
		return r.profileCredentials(ctx, p.AliasOf, depth+1)
	case KindInvalid:
		return aws.Credentials{}, p.Err
	}

	key := securestorage.ProfileKey(name)
	if c, ok := r.cached(key); ok {
		return c, nil
	}
	r.cacheMiss()
	creds, err := r.sdkCredentials(ctx, cfg, p)
	if err != nil {
		return aws.Credentials{}, err
	}
	r.store(key, creds)
	return creds, nil
}

// hop is one role assumption of a source_profile chain.
type hop struct {
	profile string
	shared  config.SharedConfig
}

// sdkCredentials resolves a profile that is not an IAM Identity Center
// profile. Chains rooted in static keys with an mfa_serial anywhere get one
// MFA-authenticated session token for the root, cached and reused by every
// chain from that root; chains rooted in an aws-fuzzy SSO profile get the
// root credentials in-process. Everything else is left to the AWS SDK.
func (r *Resolver) sdkCredentials(ctx context.Context, cfg *Config, p *Profile) (aws.Credentials, error) {
	shared, err := config.LoadSharedConfigProfile(ctx, p.Name, r.sharedConfigFiles)
	if err != nil {
		return aws.Credentials{}, err
	}

	// walk from the profile to the root of its source_profile chain
	var hops []hop
	cur, curName := shared, p.Name
	for cur.Source != nil {
		if len(hops) >= maxChainDepth {
			return aws.Credentials{}, fmt.Errorf("profile %s: source_profile chain is too deep", p.Name)
		}
		hops = append([]hop{{profile: curName, shared: cur}}, hops...)
		curName, cur = cur.SourceProfileName, *cur.Source
	}
	root, rootName := cur, curName

	mfaSerial := ""
	for _, h := range hops {
		if h.shared.MFASerial != "" {
			mfaSerial = h.shared.MFASerial
		}
	}
	if root.MFASerial != "" {
		mfaSerial = root.MFASerial
	}

	region := p.Region()
	if region == "" {
		region = r.defaultRegion(ctx)
	}

	var creds aws.Credentials
	var mfaDone bool
	switch {
	case root.Credentials.HasKeys() && mfaSerial != "":
		creds, err = r.mfaSession(ctx, rootName, root.Credentials, mfaSerial, region)
		mfaDone = true
	case rootName != p.Name && r.isSSOProfile(cfg, rootName):
		creds, err = r.profileCredentials(ctx, rootName, 1)
	default:
		return r.sdkChain(ctx, p.Name, region)
	}
	if err != nil {
		return aws.Credentials{}, err
	}

	for _, h := range hops {
		creds, err = r.assumeRole(ctx, creds, h, region, mfaDone)
		if err != nil {
			return aws.Credentials{}, fmt.Errorf("assuming role for profile %s: %w", h.profile, err)
		}
	}
	return creds, nil
}

func (r *Resolver) sharedConfigFiles(o *config.LoadSharedConfigOptions) {
	o.ConfigFiles = []string{ConfigFilePath()}
	o.CredentialsFiles = []string{CredentialsFilePath()}
}

func (r *Resolver) isSSOProfile(cfg *Config, name string) bool {
	p, err := cfg.Profile(name)
	return err == nil && (p.Kind == KindSSO || p.Kind == KindAlias)
}

func (r *Resolver) defaultRegion(ctx context.Context) string {
	if c, err := config.LoadDefaultConfig(ctx); err == nil && c.Region != "" {
		return c.Region
	}
	return stsFallbackRegion
}

// sdkChain lets the AWS SDK resolve the profile, prompting for an MFA token
// when a role in the chain requires one.
func (r *Resolver) sdkChain(ctx context.Context, name, region string) (aws.Credentials, error) {
	c, err := config.LoadDefaultConfig(ctx,
		config.WithSharedConfigProfile(name),
		config.WithSharedConfigFiles([]string{ConfigFilePath()}),
		config.WithSharedCredentialsFiles([]string{CredentialsFilePath()}),
		config.WithDefaultRegion(region),
		config.WithAssumeRoleCredentialOptions(func(o *stscreds.AssumeRoleOptions) {
			o.TokenProvider = r.mfaTokenProvider("")
			if o.Duration == 0 {
				o.Duration = assumeRoleDuration
			}
			if o.RoleSessionName == "" {
				o.RoleSessionName = sessionName()
			}
		}),
	)
	if err != nil {
		return aws.Credentials{}, err
	}
	return c.Credentials.Retrieve(ctx)
}

// mfaSession returns a cached or new MFA-authenticated session token for the
// static keys of a root profile.
func (r *Resolver) mfaSession(ctx context.Context, rootName string, static aws.Credentials, serial, region string) (aws.Credentials, error) {
	key := securestorage.MFASessionKey(rootName)
	if c, ok := r.cached(key); ok {
		return c, nil
	}
	code, err := r.mfaTokenProvider(serial)()
	if err != nil {
		return aws.Credentials{}, err
	}
	client := sts.New(sts.Options{
		Region:      region,
		Credentials: aws.NewCredentialsCache(staticProvider{static}),
	})
	out, err := client.GetSessionToken(ctx, &sts.GetSessionTokenInput{
		SerialNumber: aws.String(serial),
		TokenCode:    aws.String(code),
	})
	if err != nil {
		return aws.Credentials{}, err
	}
	creds := stsCredentials(out.Credentials)
	r.store(key, creds)
	return creds, nil
}

// assumeRole performs one hop of a chain. When the chain root already holds
// an MFA session, no further MFA prompt is made.
func (r *Resolver) assumeRole(ctx context.Context, creds aws.Credentials, h hop, region string, mfaDone bool) (aws.Credentials, error) {
	client := sts.New(sts.Options{
		Region:      region,
		Credentials: aws.NewCredentialsCache(staticProvider{creds}),
	})
	in := &sts.AssumeRoleInput{
		RoleArn:         aws.String(h.shared.RoleARN),
		RoleSessionName: aws.String(h.shared.RoleSessionName),
		DurationSeconds: aws.Int32(int32(assumeRoleDuration.Seconds())),
	}
	if d := h.shared.RoleDurationSeconds; d != nil && *d >= 15*time.Minute {
		in.DurationSeconds = aws.Int32(int32(d.Seconds()))
	}
	if h.shared.RoleSessionName == "" {
		in.RoleSessionName = aws.String(sessionName())
	}
	if h.shared.ExternalID != "" {
		in.ExternalId = aws.String(h.shared.ExternalID)
	}
	if h.shared.MFASerial != "" && !mfaDone {
		code, err := r.mfaTokenProvider(h.shared.MFASerial)()
		if err != nil {
			return aws.Credentials{}, err
		}
		in.SerialNumber = aws.String(h.shared.MFASerial)
		in.TokenCode = aws.String(code)
	}
	out, err := client.AssumeRole(ctx, in)
	if err != nil {
		return aws.Credentials{}, err
	}
	return stsCredentials(out.Credentials), nil
}

// mfaTokenProvider prompts on MFAOutput and reads a line from MFAInput. A
// token given with --token answers the first prompt instead.
func (r *Resolver) mfaTokenProvider(serial string) func() (string, error) {
	return func() (string, error) {
		if r.MFAToken != "" {
			t := r.MFAToken
			r.MFAToken = ""
			return t, nil
		}
		in, out := r.MFAInput, r.MFAOutput
		if in == nil {
			in = os.Stdin
		}
		if out == nil {
			out = os.Stderr
		}
		if serial != "" {
			fmt.Fprintf(out, "MFA token for %s: ", serial)
		} else {
			fmt.Fprint(out, "MFA token: ")
		}
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("reading MFA token: %w", err)
		}
		return strings.TrimSpace(line), nil
	}
}

type staticProvider struct{ aws.Credentials }

func (s staticProvider) Retrieve(context.Context) (aws.Credentials, error) {
	return s.Credentials, nil
}

func stsCredentials(c *ststypes.Credentials) aws.Credentials {
	return aws.Credentials{
		AccessKeyID:     aws.ToString(c.AccessKeyId),
		SecretAccessKey: aws.ToString(c.SecretAccessKey),
		SessionToken:    aws.ToString(c.SessionToken),
		CanExpire:       true,
		Expires:         aws.ToTime(c.Expiration),
	}
}

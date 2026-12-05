package sso

import (
	"context"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
	gconsole "github.com/fwdcloudsec/granted/pkg/console"
)

func NewConsole(profile, region, service string, url, verbose, noCache bool) *Console {
	return &Console{
		Profile: profile,
		Region:  region,
		Service: service,
		Url:     url,
		Verbose: verbose,
		NoCache: noCache,
	}
}

func (p *Console) Execute(ctx context.Context) error {
	return p.OpenBrowser(ctx)
}

func (p *Console) OpenBrowser(ctx context.Context) error {
	login := Login{Profile: p.Profile, NoCache: p.NoCache, Url: p.Url}
	login.LoadProfiles()
	profile, err := login.GetProfile(p.Profile)
	if err != nil {
		return err
	}

	credentials, err := login.GetCredentials(ctx)
	if err != nil {
		return err
	}

	region := p.Region
	if r := profile.Region(); r != "" {
		region = r
	}

	con := gconsole.AWS{
		Profile: p.Profile,
		Region:  region,
		Service: p.Service,
	}
	session, err := con.URL(*credentials)
	if err != nil {
		return err
	}

	return awsprofile.LaunchBrowser(session, awsprofile.BrowserTarget{Container: profile.Name, Section: profile.Section}, p.Url)
}

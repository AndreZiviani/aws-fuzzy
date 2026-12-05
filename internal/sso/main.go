package sso

import (
	"context"
	"github.com/AndreZiviani/aws-fuzzy/internal/afconfig"
	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
	"github.com/urfave/cli/v3"
)

type Login struct {
	Profile string
	// SSO, when complete, is used instead of Profile.
	SSO     awsprofile.SSOTarget
	Ask     bool
	MFATOTP string
	Verbose bool
	Url     bool
	NoCache bool

	config    *awsprofile.Config
	configErr error
}

type Console struct {
	Profile string
	Region  string
	Service string
	Url     bool
	Verbose bool
	NoCache bool
}

type Browser struct {
	Browser    string
	SSOBrowser string
	Verbose    bool
}

type CredentialProcess struct {
	Profile string
	SSO     awsprofile.SSOTarget
	MFATOTP string
	Verbose bool
}

func Command() *cli.Command {
	command := cli.Command{
		Name:  "sso",
		Usage: "SSO Utilities",
		Commands: []*cli.Command{
			{
				Name:  "login",
				Usage: "Login to AWS",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "profile", Aliases: []string{"p"}, Usage: "What profile to use", Value: "$AWS_PROFILE", Sources: cli.EnvVars("AWSFUZZY_PROFILE", "AWS_PROFILE")},
					&cli.BoolFlag{Name: "ask", Usage: "Ask before continuing"},
					&cli.StringFlag{Name: "token", Aliases: []string{"t"}, Usage: "MFA TOTP if using IAM authentication with MFA"},
					&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Enable verbose messages"},
					&cli.BoolFlag{Name: "url", Aliases: []string{"u"}, Usage: "Only print login url"},
					&cli.BoolFlag{Name: "no-cache", Aliases: []string{"n"}, Usage: "Dont use cached credentials"},
					&cli.StringFlag{Name: "session", Aliases: []string{"s"}, Usage: "Log this sso-session in instead of printing credentials for a profile"},
					&cli.BoolFlag{Name: "all", Usage: "Log every sso-session in instead of printing credentials for a profile"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					if c.IsSet("session") || c.Bool("all") {
						l := SessionLogin{Session: c.String("session"), All: c.Bool("all"), Url: c.Bool("url")}
						return l.Execute(ctx)
					}
					login := NewLogin(c.String("profile"),
						c.String("token"),
						c.Bool("ask"),
						c.Bool("verbose"),
						c.Bool("url"),
						c.Bool("no-cache"),
					)

					return login.Execute(ctx)
				},
			},
			{
				Name:  "console",
				Usage: "Open AWS Console",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "profile", Aliases: []string{"p"}, Usage: "What profile to use", Value: "$AWS_PROFILE", Sources: cli.EnvVars("AWSFUZZY_PROFILE", "AWS_PROFILE")},
					&cli.StringFlag{Name: "region", Aliases: []string{"r"}, Usage: "What AWS region to use", Value: "us-east-1", Sources: cli.EnvVars("AWS_REGION", "AWS_DEFAULT_REGION")},
					&cli.StringFlag{Name: "service", Aliases: []string{"s"}, Usage: "Open console at specific service"},
					&cli.BoolFlag{Name: "url", Aliases: []string{"u"}, Usage: "Only print login url"},
					&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Enable verbose messages"},
					&cli.BoolFlag{Name: "no-cache", Aliases: []string{"n"}, Usage: "Dont use cached credentials"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					console := NewConsole(c.String("profile"),
						c.String("region"),
						c.String("service"),
						c.Bool("url"),
						c.Bool("verbose"),
						c.Bool("no-cache"),
					)

					return console.Execute(ctx)
				},
			},
			{
				Name:  "browser",
				Usage: "Configure default browser",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "browser", Aliases: []string{"b"}, Usage: "Specify a default browser without prompts, e.g '-b firefox', '-b chrome'"},
					&cli.StringFlag{Name: "sso-browser", Aliases: []string{"s"}, Usage: "Specify a sso browser without prompts, e.g '-s firefox', '-s chrome'"},
					&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Enable verbose messages"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					browser := NewBrowser(c.String("browser"),
						c.String("sso-browser"),
						c.Bool("verbose"),
					)

					return browser.Execute(ctx)
				},
			},
			{
				Name:  "credential-process",
				Usage: "Integrate with native AWS CLI",
				Description: "Prints credentials in the credential_process format. IAM Identity Center\n" +
					"profiles pass --session, --account and --role and need no profile lookup;\n" +
					"other profiles are named with --profile.",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "session", Usage: "sso-session name"},
					&cli.StringFlag{Name: "account", Usage: "AWS account ID"},
					&cli.StringFlag{Name: "role", Usage: "IAM Identity Center role (permission set) name"},
					&cli.StringFlag{Name: "profile", Aliases: []string{"p"}, Usage: "What profile to use, when --session is not given", Value: "$AWS_PROFILE", Sources: cli.EnvVars("AWSFUZZY_PROFILE", "AWS_PROFILE")},
					&cli.StringFlag{Name: "token", Aliases: []string{"t"}, Usage: "MFA TOTP if using IAM authentication with MFA"},
					&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Enable verbose messages"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					cp := NewCredentialProcess(c.String("profile"),
						awsprofile.SSOTarget{Session: c.String("session"), Account: c.String("account"), Role: c.String("role")},
						c.String("token"),
						c.Bool("verbose"),
					)

					return cp.Execute(ctx)
				},
			},
			{
				Name:  "migrate",
				Usage: "Convert profiles from the aws_fuzzy_sso_* keys to the current format",
				Description: "Rewrites old-format profiles to a single credential_process line with\n" +
					"--session, --account and --role, and renames the aws_fuzzy_sso_* keys of\n" +
					"sso-sessions to sso_start_url and sso_region. Comments, profile names and\n" +
					"every other section and key are kept. Prints a diff unless --write is given.",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "file", Aliases: []string{"f"}, Usage: "AWS config file (default: $AWS_CONFIG_FILE or ~/.aws/config)"},
					&cli.BoolFlag{Name: "write", Aliases: []string{"w"}, Usage: "Apply the changes, keeping a timestamped backup"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					m := Migrate{File: c.String("file"), Write: c.Bool("write")}
					return m.Execute(ctx)
				},
			},
			{
				Name:  "sync",
				Usage: "Add a profile for every IAM Identity Center role that has none",
				Description: "Lists the accounts and roles each sso-session grants and appends a profile\n" +
					"for every (session, account, role) that no profile covers. Existing profiles\n" +
					"are never renamed, rewritten or removed; profiles whose role is no longer\n" +
					"granted are reported. Prints what it would add unless --write is given.\n\n" +
					"Name placeholders: {account} (account name), {account_id}, {role}, {session}.\n" +
					"Names are lowercased, other characters become '-', and duplicates get a\n" +
					"numeric suffix.",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "session", Aliases: []string{"s"}, Usage: "Only sync this sso-session (default: all)"},
					&cli.StringFlag{Name: "name", Usage: "Template for new profile names", Value: DefaultNameTemplate},
					&cli.BoolFlag{Name: "write", Aliases: []string{"w"}, Usage: "Append the new profiles, keeping a timestamped backup"},
					&cli.BoolFlag{Name: "url", Aliases: []string{"u"}, Usage: "Only print the login url if a login is needed"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					s := Sync{Session: c.String("session"), Template: c.String("name"), Write: c.Bool("write"), Url: c.Bool("url")}
					return s.Execute(ctx)
				},
			},
			{
				Name:  "profiles",
				Usage: "List profiles as tab-separated name, account, role and session",
				Description: "Prints one line per profile of the AWS config and credentials files,\n" +
					"sorted by name, with no header, for shell pickers:\n\n" +
					"   aws-fuzzy sso profiles | fzf | cut -f1\n\n" +
					"Role and session are set for IAM Identity Center profiles; the account is\n" +
					"also taken from role_arn. Reads only the files: no AWS call, no keychain.",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "session", Aliases: []string{"s"}, Usage: "Only list profiles of this sso-session"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					p := Profiles{Session: c.String("session")}
					return p.Execute()
				},
			},
			{
				Name:  "status",
				Usage: "Show the stored token of each sso-session",
				Description: "For each sso-session, shows until when the token in the keychain is valid\n" +
					"and whether a refresh token is held. Never refreshes nor logs in.",
				Action: func(ctx context.Context, c *cli.Command) error {
					s := Status{}
					return s.Execute()
				},
			},
		},
	}

	_ = afconfig.SetupConfigFolder()

	return &command
}

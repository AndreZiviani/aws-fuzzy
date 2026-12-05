# aws-fuzzy
[![Coverage Status](https://coveralls.io/repos/github/AndreZiviani/aws-fuzzy/badge.svg?branch=master)](https://coveralls.io/github/AndreZiviani/aws-fuzzy?branch=master)
[![Actions](https://github.com/AndreZiviani/aws-fuzzy/actions/workflows/release.yml/badge.svg)](https://github.com/AndreZiviani/aws-fuzzy/actions)

**aws-fuzzy was previously developed in Python, old code is available [here](https://github.com/AndreZiviani/aws-fuzzy/tree/legacy-python)**

aws-fuzzy is a tool to retrieve information from multiple AWS services.

- **AWS Config**: Retrieve inventory information from AWS Config
- **Chart**: Plot the connection between different AWS components (e.g. VPC Peering)
- **SSH**: Search EC2 instances using [fuzzy finder](https://github.com/junegunn/fzf)
- **SSM**: Open a shell, forward a port or run a command on an EC2 instance via SSM Session Manager
- **SSO**: Login and export AWS credentials as environment variables
- **Cache**: all results can be optionally cached to improve performance


# Install

Check the releases page [here](https://github.com/AndreZiviani/aws-fuzzy/releases)

The release binaries embed the AWS `session-manager-plugin` (version in `internal/ssm_plugin/plugin.version`), which `ssm` needs, so nothing else has to be installed.

## Build from source

The plugin binaries are not in the repository. A build can embed one or use the one on your machine.

**Without the embedded plugin** (the default, for `go build` and `go install`):

```sh
go build -o aws-fuzzy ./cmd/aws-fuzzy
```

`aws-fuzzy ssm` then runs the `session-manager-plugin` found on `PATH`. If there is none it stops with an error before a session is started. Either [install the AWS plugin](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html) or build with the plugin embedded.

**With the embedded plugin**, as in the releases:

```sh
./internal/ssm_plugin/update_assets.sh
go build -tags embedplugin -o aws-fuzzy ./cmd/aws-fuzzy
```

The script downloads the plugin for every platform from the official AWS locations into `internal/ssm_plugin/assets/` (ignored by git), checks the signatures AWS publishes, and fails unless each binary matches the sha256 pinned in `internal/ssm_plugin/plugin.sha256`. Run it again whenever the pinned version changes. It needs `bash`, `curl`, `unzip`, `tar`, `file`, `gpg`, `git`, `go`, `dpkg-deb` (or `bsdtar`, or `ar`) and `sha256sum` or `shasum`; `osslsigncode` is optional, and a missing one only costs the Authenticode check of the Windows binary. With the tag but without running the script the build fails, because the files to embed are missing.

To move to a newer plugin version on purpose, run `./internal/ssm_plugin/update_assets.sh --update-manifest [VERSION]` on macOS with `osslsigncode` installed, and commit the changed `plugin.version` and `plugin.sha256`.

`goreleaser release --snapshot --clean` builds every target as a release does, without publishing.


# Usage

aws-fuzzy will query AWS services using the profile specified from environment variable `AWS_PROFILE` or from a runtime parameter `-p`, the credentials are retrieved from environment variables or from `~/.aws/credentials`.
Each option can be specified via environment variables.

```sh
Usage:
  aws-fuzzy [OPTIONS] <command>

Help Options:
  -h, --help  Show this help message

Available commands:
  chart   Chart
  config  Interact with AWS Config inventory
  ssh     SSH to EC2 instances
  ssm     Interact with EC2 instances via SSM
  sso     SSO Utilities
```

## Config

The `config` module queries AWS Config service (with an optional `aggregator` parameter).

```sh
Usage:
  aws-config [OPTIONS] config <command>

Interact with AWS Config inventory

Help Options:
  -h, --help      Show this help message

Available commands:
  acm             Query ACM resources in AWS Config inventory
  apigw           Query ApiGateway resources in AWS Config inventory
  apigwv2         Query ApiGatewayV2 resources in AWS Config inventory
  asg             Query AutoScaling resources in AWS Config inventory
  cb              Query CodeBuild resources in AWS Config inventory
  cf              Query CloudFront resources in AWS Config inventory
  cfn             Query CloudFormation resources in AWS Config inventory
  config          Query Config resources in AWS Config inventory
  cp              Query CodePipeline resources in AWS Config inventory
  ct              Query CloudTrail resources in AWS Config inventory
  cw              Query CloudWatch resources in AWS Config inventory
  dynamo          Query DynamoDB resources in AWS Config inventory
  eb              Query ElasticBeanstalk resources in AWS Config inventory
  ec2             Query EC2 resources in AWS Config inventory
  elb             Query ElasticLoadBalancing resources in AWS Config inventory
  elbv2           Query ElasticLoadBalancingV2 resources in AWS Config inventory
  es              Query Elasticsearch resources in AWS Config inventory
  iam             Query IAM resources in AWS Config inventory
  kms             Query KMS resources in AWS Config inventory
  lambda          Query Lambda resources in AWS Config inventory
  qldb            Query QLDB resources in AWS Config inventory
  rds             Query RDS resources in AWS Config inventory
  redshift        Query Redshift resources in AWS Config inventory
  s3              Query S3 resources in AWS Config inventory
  servicecatalog  Query ServiceCatalog resources in AWS Config inventory
  shield          Query Shield resources in AWS Config inventory
  shieldreg       Query ShieldRegional resources in AWS Config inventory
  sns             Query SNS resources in AWS Config inventory
  sqs             Query SQS resources in AWS Config inventory
  ssm             Query SSM resources in AWS Config inventory
  waf             Query WAF resources in AWS Config inventory
  wafreg          Query WAFRegional resources in AWS Config inventory
  wafv2           Query WAFv2 resources in AWS Config inventory
  xray            Query XRay resources in AWS Config inventory
```

Each module can have different options, `ec2` for example have additional options due to its large number of resources

```sh
Usage:
  aws-fuzzy [OPTIONS] config ec2 [ec2-OPTIONS]

Query EC2 resources in AWS Config inventory

Help Options:
  -h, --help         Show this help message

[ec2 command options]
      -t, --type=    Filter by EC2 resource (case sensitive):
                     CustomerGateway, EgressOnlyInternetGateway, EIP, FlowLog, Host, Instance, InternetGateway, NatGateway, NetworkAcl,
                     NetworkInterface, RegisteredHAInstance, RouteTable, SecurityGroup, Subnet, Volume, VPCEndpoint, VPCEndpointService,
                     VPCPeeringConnection, VPC, VPNConnection, VPNGateway (default: Instance)
      -p, --profile= What profile to use (default: default) [$AWS_PROFILE]
          --pager    Pipe output to less
      -a, --account= Filter Config resources to this account
      -s, --select=  Custom select to filter results (default: resourceId, accountId, awsRegion, configuration, tags)
      -f, --filter=  Use a custom query to filter results
      -l, --limit=   Limit the number of results (default: 0)
```

## Chart

It can also plot a graph of the relationship between resources.

```sh
Usage:
  main [OPTIONS] chart peering

Chart relationship between resources

Help Options:
  -h, --help      Show this help message

Available commands:
  nm        Chart NetworkManager topology
  peering   Chart peering relationship
  tgroutes  Chart TransitGateway route tables
```

A graph is generated in HTML format, with account name based on profiles defined AWS config file.
The HTML file containing the graph is saved in the current directory.

## SSH

Use [fuzzy finder](https://github.com/junegunn/fzf) to select and SSH to instances.

```sh
Usage:
  aws-fuzzy [OPTIONS] ssh [ssh-OPTIONS]

SSH to EC2 instances

Help Options:
  -h, --help         Show this help message

[ssh command options]
      -p, --profile= What profile to use (default: default) [$AWS_PROFILE]
      -u, --user=    Username to use with SSH (default: $USER) [$AWSFUZZY_SSH_USER]
      -k, --key=     Key to use with SSH (default: ~/.ssh/id_rsa) [$AWSFUZZY_SSH_KEY]
```

## SSM

Interact with EC2 instances through SSM Session Manager, without needing SSH
access or a bastion host. Only instances that are running, registered with SSM
and reachable are listed.

```sh
Usage:
  aws-fuzzy [OPTIONS] ssm <command>

Interact with EC2 instances via SSM

Available commands:
  session      Start a session on a EC2 instance
  portforward  Start a portforwarding session on a EC2 instance
  run          Run a command on a EC2 instance and print its output
```

Every subcommand accepts the same target options:

```sh
      -p, --profile=          What profile to use (default: $AWS_PROFILE) [$AWSFUZZY_PROFILE, $AWS_PROFILE]
      -r, --region=           What AWS region to use (default: us-east-1) [$AWS_REGION, $AWS_DEFAULT_REGION]
      -i, --instance=         Target instance, by instance id, Name tag or private IP
          --non-interactive   Never open the instance picker, fail instead if the target is
                              missing or ambiguous
```

Omit `-i` and you get the fuzzy picker, as before. Pass it and the instance is
resolved directly:

```sh
# by instance id, Name tag or private IP
aws-fuzzy ssm session -i i-0123456789abcdef0
aws-fuzzy ssm session -i web-prod-1
aws-fuzzy ssm session -i 10.0.1.5
```

A query is matched against the instance id, then the private IP, then the
`Name` tag exactly, then the `Name` tag as a substring — the first of those
that hits anything wins. If a query matches several instances the picker opens
containing just those candidates; with `--non-interactive` it fails instead and
lists their instance ids.

### run

`ssm run` sends a single shell command to one instance, waits for it, prints
its output and exits with the remote exit code, so it composes with other
commands in a script:

```sh
$ aws-fuzzy ssm run -i web-prod-1 -c 'systemctl is-active nginx'
active
$ echo $?
0

$ aws-fuzzy ssm run -i web-prod-1 -c 'exit 3'; echo $?
3
```

```sh
      -c, --command=  Command to run on the remote instance (required)
          --timeout=  How long to wait for the command to finish, in seconds (default: 60)
```

A command that exceeds `--timeout` exits `124`, matching `timeout(1)`. SSM
truncates command output at 24000 bytes; when that happens `run` prints what it
received and warns on stderr.

## SSO

Log in to AWS IAM Identity Center (SSO), cache the access token and the role
credentials in the OS keychain, and hand credentials to the AWS CLI, SDKs and
the other aws-fuzzy commands.

```sh
Available commands:
  login               Login to AWS and print credentials as shell exports
  console             Open AWS Console
  browser             Configure default browser
  credential-process  Integrate with native AWS CLI
  migrate             Convert profiles from the aws_fuzzy_sso_* keys to the current format
  sync                Add a profile for every IAM Identity Center role that has none
  profiles            List profiles as tab-separated name, account, role and session
  status              Show the stored token of each sso-session
```

### Profile format

An `sso-session` uses the standard keys. A profile only needs a
`credential_process` line that names the session, the account and the role:

```ini
[sso-session corp]
sso_start_url = https://example.awsapps.com/start
sso_region    = sa-east-1

[profile prod-admin]
credential_process = aws-fuzzy sso credential-process --session corp --account 111111111111 --role admin
```

The profile has no `sso_*` keys, so the AWS CLI and SDKs run aws-fuzzy instead
of resolving SSO themselves, and `credential-process --session --account
--role` does not look the profile up at all. The token is kept per
`sso-session`, so two sessions may share one start URL (two identities on one
portal). Optional browser keys on the session, such as
`aws_fuzzy_firefox_color` and `aws_fuzzy_firefox_icon`, still apply.

Other profiles keep working through `-p` in every aws-fuzzy command:

- native SSO profiles (`sso_session`, `sso_account_id`, `sso_role_name`) use
  the same keychain token as above;
- static keys, `role_arn`/`source_profile` chains and foreign
  `credential_process` lines are resolved by the AWS SDK. When a chain rooted
  in static keys has an `mfa_serial`, aws-fuzzy asks for the MFA code once
  (on stderr, or take it from `--token`), caches an MFA session for the root
  profile and reuses it for every chain from that root;
- `credential_process = aws-fuzzy sso credential-process --profile other`
  wraps another profile, for example to give a tool an MFA chain with
  keychain caching.

Temporary credentials are cached in the keychain until they expire; `-n`
ignores the cache. Concurrent invocations (terraform, several shells) wait
on a per-session lock under `~/.aws-fuzzy/locks`, so they share one browser
login and one token refresh.

#### Listing profiles

`aws-fuzzy sso profiles` prints one line per profile, sorted by name, with
the tab-separated columns name, account, role and session, and no header. It
reads only the AWS config and credentials files (no AWS call, no keychain),
so shell pickers can call it every time:

```sh
profile=$(aws-fuzzy sso profiles | fzf | cut -f1)
aws-fuzzy sso profiles --session corp   # only one sso-session
```

Role and session are filled for SSO profiles; other profiles show the account
of their `role_arn`, if any.

### Migrating from the old format

Earlier versions used `aws_fuzzy_sso_*` keys on every profile and session.
Those profiles now fail with a pointer to `migrate`, which rewrites them in
place, keeping profile names, comments and every other section and key:

```sh
aws-fuzzy sso migrate            # print the diff
aws-fuzzy sso migrate --write    # apply it, keeping config.bak-<timestamp>
```

Role credentials now live in their own keychain service
(`aws-fuzzy-role-credentials`), apart from SSO tokens, so the first run after
upgrading fetches them again. Old entries are left in the keychain.

### Adding profiles for new roles

`aws-fuzzy sso sync` lists the accounts and roles each `sso-session` grants
and adds a profile for every (session, account, role) that no profile covers.
It never renames, rewrites or removes a profile, and reports profiles whose
role is no longer granted.

```sh
aws-fuzzy sso sync                              # print what it would add
aws-fuzzy sso sync --session corp --write       # apply, with a backup
aws-fuzzy sso sync --name '{session}-{account}-{role}'
```

Names default to `{account}-{role}` (account name), lowercased, with other
characters turned into `-` and a numeric suffix when taken. `{account_id}`
and `{session}` are also available.

### Login, console and browser

```sh
eval $(aws-fuzzy sso login -p prod-admin)   # export credentials
aws-fuzzy sso console -p prod-admin         # open the console
aws-fuzzy sso browser                       # choose the browser
```

To log sessions in up front, for example before starting terraform, and to
see what the keychain holds:

```sh
aws-fuzzy sso login --session corp   # or --all for every sso-session
aws-fuzzy sso status
SESSION  TOKEN    EXPIRES                    REFRESH TOKEN
corp     valid    2026-12-05T18:00:00-03:00  yes
other    none     -                          no
```

`status` only reads the keychain; it never refreshes a token nor logs in.

Login tries the PKCE authorization code flow first and falls back to the
device code flow over SSH, in containers and CI, with `-u`, or when
`AWS_FUZZY_USE_DEVICE_CODE=true`.

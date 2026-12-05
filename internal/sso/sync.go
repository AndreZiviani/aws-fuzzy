package sso

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/AndreZiviani/aws-fuzzy/internal/awsprofile"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sso"
)

// DefaultNameTemplate names new profiles after the account and the role.
const DefaultNameTemplate = "{account}-{role}"

// Sync adds a profile for every role IAM Identity Center grants that no
// profile covers yet. It never changes or removes existing profiles.
type Sync struct {
	Session  string
	Template string
	Write    bool
	Url      bool
}

// AccountRole is one role of one account, as listed by IAM Identity Center.
type AccountRole struct {
	AccountID   string
	AccountName string
	Role        string
}

// NewProfile is a profile that sync would add.
type NewProfile struct {
	Name        string
	AccountName string
	Target      awsprofile.SSOTarget
}

// StaleProfile is an existing profile whose role is no longer granted.
type StaleProfile struct {
	Name   string
	Target awsprofile.SSOTarget
}

// SyncPlan is what sync would do.
type SyncPlan struct {
	Add   []NewProfile
	Stale []StaleProfile
}

var (
	unsafeNameChars = regexp.MustCompile(`[^a-z0-9._-]+`)
	repeatedDashes  = regexp.MustCompile(`-{2,}`)
)

// profileName fills a name template and sanitises the result: lowercase,
// with runs of other characters replaced by "-".
func profileName(template string, session string, ar AccountRole) string {
	name := strings.NewReplacer(
		"{account}", ar.AccountName,
		"{account_id}", ar.AccountID,
		"{role}", ar.Role,
		"{session}", session,
	).Replace(template)
	name = unsafeNameChars.ReplaceAllString(strings.ToLower(name), "-")
	name = repeatedDashes.ReplaceAllString(name, "-")
	return strings.Trim(name, "-")
}

// planSync compares the roles granted to each session in discovered with
// the profiles in cfg. Sessions missing from discovered are left alone.
func planSync(cfg *awsprofile.Config, discovered map[string][]AccountRole, template string) SyncPlan {
	if template == "" {
		template = DefaultNameTemplate
	}
	covered := map[awsprofile.SSOTarget]bool{}
	taken := map[string]bool{}
	var plan SyncPlan
	granted := map[awsprofile.SSOTarget]bool{}
	for session, roles := range discovered {
		for _, ar := range roles {
			granted[awsprofile.SSOTarget{Session: session, Account: ar.AccountID, Role: ar.Role}] = true
		}
	}

	for _, name := range cfg.ProfileNames {
		taken[name] = true
		p, _ := cfg.Profile(name)
		if p.Kind != awsprofile.KindSSO {
			continue
		}
		covered[p.SSO] = true
		if _, synced := discovered[p.SSO.Session]; synced && !granted[p.SSO] {
			plan.Stale = append(plan.Stale, StaleProfile{Name: name, Target: p.SSO})
		}
	}

	sessions := make([]string, 0, len(discovered))
	for s := range discovered {
		sessions = append(sessions, s)
	}
	sort.Strings(sessions)
	for _, session := range sessions {
		roles := append([]AccountRole(nil), discovered[session]...)
		sort.Slice(roles, func(i, j int) bool {
			if roles[i].AccountName != roles[j].AccountName {
				return roles[i].AccountName < roles[j].AccountName
			}
			if roles[i].AccountID != roles[j].AccountID {
				return roles[i].AccountID < roles[j].AccountID
			}
			return roles[i].Role < roles[j].Role
		})
		for _, ar := range roles {
			target := awsprofile.SSOTarget{Session: session, Account: ar.AccountID, Role: ar.Role}
			if covered[target] {
				continue
			}
			covered[target] = true
			base := profileName(template, session, ar)
			if base == "" {
				base = ar.AccountID
			}
			name := base
			for n := 2; taken[name]; n++ {
				name = fmt.Sprintf("%s-%d", base, n)
			}
			taken[name] = true
			plan.Add = append(plan.Add, NewProfile{Name: name, AccountName: ar.AccountName, Target: target})
		}
	}
	return plan
}

// executableFor returns the aws-fuzzy executable most existing profiles
// use, so new profiles call it the same way.
func executableFor(cfg *awsprofile.Config) string {
	count := map[string]int{}
	best := "aws-fuzzy"
	for _, name := range cfg.ProfileNames {
		p, _ := cfg.Profile(name)
		if args, ok := awsprofile.ParseCredentialProcess(p.CredentialProcess()); ok {
			count[args.Executable]++
			if count[args.Executable] > count[best] {
				best = args.Executable
			}
		}
	}
	return best
}

// renderAdditions returns content with the planned profiles appended.
func renderAdditions(content string, plan SyncPlan, executable string) string {
	var b strings.Builder
	b.WriteString(content)
	nl := "\n"
	if strings.Contains(content, "\r\n") {
		nl = "\r\n"
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		b.WriteString(nl)
	}
	for _, p := range plan.Add {
		if b.Len() > 0 {
			b.WriteString(nl)
		}
		fmt.Fprintf(&b, "[profile %s]%scredential_process = %s%s", p.Name, nl, awsprofile.FormatCredentialProcess(executable, p.Target), nl)
	}
	return b.String()
}

// listRoles returns every role the token grants, across all accounts.
func listRoles(ctx context.Context, client *sso.Client, accessToken string) ([]AccountRole, error) {
	var out []AccountRole
	accounts := sso.NewListAccountsPaginator(client, &sso.ListAccountsInput{AccessToken: &accessToken})
	for accounts.HasMorePages() {
		page, err := accounts.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("listing accounts: %w", err)
		}
		for _, a := range page.AccountList {
			roles := sso.NewListAccountRolesPaginator(client, &sso.ListAccountRolesInput{AccessToken: &accessToken, AccountId: a.AccountId})
			for roles.HasMorePages() {
				rp, err := roles.NextPage(ctx)
				if err != nil {
					return nil, fmt.Errorf("listing roles of account %s: %w", aws.ToString(a.AccountId), err)
				}
				for _, r := range rp.RoleList {
					out = append(out, AccountRole{
						AccountID:   aws.ToString(a.AccountId),
						AccountName: aws.ToString(a.AccountName),
						Role:        aws.ToString(r.RoleName),
					})
				}
			}
		}
	}
	return out, nil
}

func (s *Sync) Execute(ctx context.Context) error {
	cfg, err := awsprofile.Load()
	if err != nil {
		return err
	}
	for _, name := range cfg.ProfileNames {
		p, _ := cfg.Profile(name)
		if p.Kind == awsprofile.KindInvalid && errors.Is(p.Err, awsprofile.ErrOldFormat) {
			return fmt.Errorf("profile %s uses the old format; run `aws-fuzzy sso migrate --write` before syncing", name)
		}
	}

	sessions := cfg.SessionNames
	if s.Session != "" {
		sessions = []string{s.Session}
	}
	if len(sessions) == 0 {
		return errors.New("no [sso-session] sections found in " + awsprofile.ConfigFilePath())
	}

	tokens, err := awsprofile.NewTokenManager(s.Url)
	if err != nil {
		return err
	}
	discovered := map[string][]AccountRole{}
	for _, name := range sessions {
		session, err := cfg.Session(name)
		if err != nil {
			return err
		}
		token, err := tokens.Token(ctx, session)
		if err != nil {
			return fmt.Errorf("sso-session %s: %w", name, err)
		}
		roles, err := listRoles(ctx, sso.NewFromConfig(aws.Config{Region: session.Region}), token.AccessToken)
		if err != nil {
			return fmt.Errorf("sso-session %s: %w", name, err)
		}
		discovered[name] = roles
	}

	plan := planSync(cfg, discovered, s.Template)
	for _, st := range plan.Stale {
		fmt.Fprintf(os.Stderr, "warning: profile %s: role %s in account %s is no longer granted by sso-session %s\n", st.Name, st.Target.Role, st.Target.Account, st.Target.Session)
	}
	if len(plan.Add) == 0 {
		fmt.Fprintln(os.Stderr, "Every granted role already has a profile.")
		return nil
	}

	path := awsprofile.ConfigFilePath()
	orig, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated := renderAdditions(string(orig), plan, executableFor(cfg))
	if !s.Write {
		fmt.Print(unifiedDiff(path, string(orig), updated))
		fmt.Fprintf(os.Stderr, "\n%d profiles to add. Nothing written. Run again with --write to apply.\n", len(plan.Add))
		return nil
	}
	backup, err := writeWithBackup(path, []byte(updated))
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Added %d profiles to %s (backup: %s)\n", len(plan.Add), path, backup)
	return nil
}

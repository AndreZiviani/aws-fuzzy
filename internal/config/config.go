package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/AndreZiviani/aws-fuzzy/internal/sso"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	awsconfig "github.com/aws/aws-sdk-go-v2/service/configservice"
)

func New(profile, account, region, selectFilter, filter, service, serviceType string, pager bool, limit int) *Config {
	config := Config{
		Profile: profile,
		Account: account,
		Region:  region,
		Select:  selectFilter,
		Filter:  filter,
		Service: service,
		Type:    serviceType,
		Pager:   pager,
		Limit:   limit,
	}

	return &config
}

func (p *Config) Execute(ctx context.Context) error {
	results, err := p.QueryConfig(ctx)
	if err != nil {
		return err
	}

	return p.Print(results)
}

// Pretty print json output
func (p *Config) Print(slices []string) error {

	pretty := prettyResults(slices)

	if p.Pager {
		// less
		cmd := exec.Command("less")
		cmd.Stdin = strings.NewReader(pretty)
		cmd.Stdout = os.Stdout
		return cmd.Run()
	}

	fmt.Printf("%s\n", pretty)
	return nil
}

// prettyResults joins the JSON documents returned by AWS Config into one
// indented JSON array.
func prettyResults(slices []string) string {
	var prettyJSON bytes.Buffer

	tmp := strings.Join(slices[:], ",")
	tmp = fmt.Sprintf("[%s]", tmp)
	_ = json.Indent(&prettyJSON, []byte(tmp), "", "  ")

	return prettyJSON.String()
}

// buildQuery assembles the AWS Config select expression. accountFilter is
// either empty or a clause starting with " AND ".
func buildQuery(selectFilter, service, serviceType, filter, accountFilter string) string {
	where := fmt.Sprintf("resourceType like 'AWS::%s::%s'", service, serviceType)
	if filter != "" {
		where += fmt.Sprintf(" and %s", filter)
	}
	return fmt.Sprintf("SELECT %s WHERE %s %s", selectFilter, where, accountFilter)
}

func (p *Config) QueryConfig(ctx context.Context) ([]string, error) {
	login := sso.Login{Profile: p.Profile}
	creds, err := login.GetCredentials(ctx)
	if err != nil {
		return nil, err
	}

	cfg, err := sso.NewAwsConfig(ctx, creds, config.WithRegion(p.Region))
	if err != nil {
		return nil, err
	}

	configclient := awsconfig.NewFromConfig(cfg)

	// Searching for available aggregators
	tmp, err := configclient.DescribeConfigurationAggregators(ctx,
		&awsconfig.DescribeConfigurationAggregatorsInput{},
	)
	if err != nil {
		// TODO: use local resources when no aggregators are available
		fmt.Printf("failed to describe configuration aggregators, %s\n", err)
		return nil, err
	}

	aggregators := tmp.ConfigurationAggregators

	if len(aggregators) == 0 {
		return nil, errors.New("could not find any aggregators")
	}

	// Filter results to an account, if specified by the user
	accountFilter := ""
	if p.Account != "" {
		account, err := login.GetProfile(p.Account)
		if account == nil {
			fmt.Printf("failed to get account %s, %s\n", p.Account, err)
			return nil, err
		}
		accountFilter = fmt.Sprintf(" AND accountId like '%s'", account.AccountID())
	}

	query := buildQuery(p.Select, p.Service, p.Type, p.Filter, accountFilter)

	configPag := awsconfig.NewSelectAggregateResourceConfigPaginator(
		configclient,
		&awsconfig.SelectAggregateResourceConfigInput{
			ConfigurationAggregatorName: aggregators[0].ConfigurationAggregatorName,
			Expression:                  aws.String(query),
			MaxResults:                  100,
		},
	)
	results := make([]string, 0)
	for configPag.HasMorePages() {
		tmp, err := configPag.NextPage(ctx)
		if err != nil {
			fmt.Printf("failed to query config aggregator, %s\n", err)
			return nil, err
		}

		results = append(results, tmp.Results...)
	}

	return results, nil

}

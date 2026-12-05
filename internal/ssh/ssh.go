package ssh

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/AndreZiviani/aws-fuzzy/internal/sso"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func New(profile, user, key string) *Ssh {
	keyPath := key
	// Expand ~ if present
	if key == "~" {
		keyPath, _ = os.UserHomeDir()
	} else if key != "" && key[0] == '~' {
		homeDir, _ := os.UserHomeDir()
		keyPath = fmt.Sprintf("%s/%s", homeDir, key[2:])
	}

	ssh := Ssh{
		Profile: profile,
		User:    user,
		Key:     keyPath,
	}

	return &ssh
}

func (p *Ssh) DoSsh(ip string) {
	cmd := exec.Command("ssh", "-l", p.User, "-i", p.Key, ip)
	cmd.Stdout = os.Stdout
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	_ = cmd.Run()
}

func (p *Ssh) GetInstances(ctx context.Context) (*ec2.DescribeInstancesOutput, error) {
	login := sso.Login{Profile: p.Profile}

	creds, err := login.GetCredentials(ctx)
	if err != nil {
		return nil, err
	}

	cfg, err := sso.NewAwsConfig(ctx, creds)
	if err != nil {
		return nil, err
	}

	ec2client := ec2.NewFromConfig(cfg)

	instances, err := ec2client.DescribeInstances(ctx,
		&ec2.DescribeInstancesInput{
			Filters: []ec2types.Filter{
				{
					Name:   aws.String("instance-state-name"),
					Values: []string{"running"},
				},
			},
			MaxResults: aws.Int32(1000),
		},
	)
	if err != nil {
		fmt.Printf("failed to describe instances, %s\n", err)
		return nil, err
	}

	return instances, nil

}

func (p *Ssh) Execute(ctx context.Context) error {
	instances, err := p.GetInstances(ctx)
	if err != nil {
		return err
	}

	instance, err := tui(instances)
	if err != nil {
		return err
	}

	p.DoSsh(aws.ToString(instance.PrivateIpAddress))
	return nil
}

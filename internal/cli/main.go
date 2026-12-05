package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/AndreZiviani/aws-fuzzy/internal/ssh"

	"github.com/AndreZiviani/aws-fuzzy/internal/chart"
	"github.com/AndreZiviani/aws-fuzzy/internal/config"
	"github.com/AndreZiviani/aws-fuzzy/internal/eks"
	"github.com/AndreZiviani/aws-fuzzy/internal/ssm"
	"github.com/AndreZiviani/aws-fuzzy/internal/sso"
	"github.com/urfave/cli/v3"
)

var (
	version string
)

func Run() error {

	if len(version) == 0 {
		version = "Unknown version, manually compiled from git?"
	}

	flags := []cli.Flag{
		&cli.BoolFlag{Name: "verbose", Usage: "Log debug messages", Local: true},
	}

	app := &cli.Command{
		Flags:       flags,
		Name:        "aws-fuzzy",
		Usage:       "https://github.com/AndreZiviani/aws-fuzzy",
		UsageText:   "aws-fuzzy [global options] command [command options] [arguments...]",
		Version:     version,
		HideVersion: false,
		Commands: []*cli.Command{
			ssh.Command(),
			config.Command(),
			chart.Command(),
			sso.Command(),
			ssm.Command(),
			eks.Command(),
		},
		EnableShellCompletion: true,
	}

	err := app.Run(context.Background(), os.Args)
	if err != nil {
		fmt.Println(err)

		os.Exit(1)
	}

	return err
}

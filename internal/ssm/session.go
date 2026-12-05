package ssm

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/AndreZiviani/aws-fuzzy/internal/ssm_plugin"
	"github.com/AndreZiviani/aws-fuzzy/internal/tracing"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsssm "github.com/aws/aws-sdk-go-v2/service/ssm"
	opentracing "github.com/opentracing/opentracing-go"
)

func NewSession(profile, region, shell, instance string, nonInteractive bool) *Session {
	session := Session{
		Profile:        profile,
		Region:         region,
		Shell:          shell,
		Instance:       instance,
		NonInteractive: nonInteractive,
	}

	return &session
}

func (p *Session) DoSsm(ctx context.Context, cfg aws.Config, id string) error {
	span, ctx := opentracing.StartSpanFromContext(ctx, "ssmsession")
	defer span.Finish()

	input := &awsssm.StartSessionInput{
		Target:       &id,
		DocumentName: aws.String(docInteractiveCommand),
		Parameters: map[string][]string{
			"command": []string{p.Shell},
		},
	}
	inputJson, _ := json.Marshal(input)

	// The RunPlugin error is ignored below, so extract the plugin first and
	// report a failure before a session is started.
	if _, err := ssm_plugin.ExtractAssets(); err != nil {
		return err
	}

	ssmclient := awsssm.NewFromConfig(cfg)

	session, err := ssmclient.StartSession(ctx, input)
	sessionJson, _ := json.Marshal(session)

	if err != nil {
		return err
	}

	/*
		// we cant incluse the plugin directly here because it is mostly unmaintained
		// maybe this issue will be fixed and we could try to embed the plugin here
		// https://github.com/aws/session-manager-plugin/issues/1

		input = []string{
			"ignored",
			string(sessionJson),
			p.Region,
			"StartSession",
			p.Profile,
			fmt.Sprintf("{\"Target\":\"%s\"}",
			id,
			fmt.Sprintf("https://ssm.%s.amazonaws.com", p.Region,
		}

		session.ValidadeInputAndStartSession(input, os.Stdout)
	*/

	// for now we have to use the embeded the binary
	_ = ssm_plugin.RunPlugin(
		string(sessionJson),
		p.Region,
		"StartSession",
		p.Profile,
		string(inputJson),
	)

	_, err = ssmclient.TerminateSession(ctx, &awsssm.TerminateSessionInput{
		SessionId: session.SessionId,
	})

	return err
}

func (p *Session) Execute(ctx context.Context) error {
	closer, err := tracing.InitTracing()
	if err != nil {
		fmt.Printf("failed to initialize tracing, %s\n", err)
	}
	defer func() { _ = closer.Close() }()

	tracer := opentracing.GlobalTracer()
	span, ctx := opentracing.StartSpanFromContextWithTracer(ctx, tracer, "ssm")

	if err := validateTarget(p.Instance, p.NonInteractive); err != nil {
		return err
	}

	cfg, err := newConfig(ctx, p.Profile, p.Region)
	if err != nil {
		return err
	}

	instance, err := resolveInstance(ctx, cfg, p.Instance, p.NonInteractive)
	if err != nil {
		return err
	}

	span.Finish()

	return p.DoSsm(ctx, cfg, aws.ToString(instance.InstanceId))
}

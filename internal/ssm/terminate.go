package ssm

import (
	"context"
	"errors"

	awsssm "github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/smithy-go"
)

type sessionTerminator interface {
	TerminateSession(context.Context, *awsssm.TerminateSessionInput, ...func(*awsssm.Options)) (*awsssm.TerminateSessionOutput, error)
}

// terminateSession ends a session after the plugin has returned, so that a
// plugin that died without closing it does not leave it open.
//
// A ValidationException is not reported. SSM answered this call with
// "ValidationException: Session is not in a valid state" after a session was
// left with exit, when there was nothing left to terminate. The session ID
// comes from StartSession, so it is not a malformed request.
func terminateSession(ctx context.Context, client sessionTerminator, sessionID *string) error {
	_, err := client.TerminateSession(ctx, &awsssm.TerminateSessionInput{
		SessionId: sessionID,
	})

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorCode() == "ValidationException" {
		return nil
	}

	return err
}

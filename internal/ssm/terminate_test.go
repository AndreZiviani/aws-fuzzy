package ssm

import (
	"context"
	"errors"
	"testing"

	awsssm "github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/smithy-go"
)

type fakeTerminator struct {
	err    error
	called string
}

func (f *fakeTerminator) TerminateSession(_ context.Context, in *awsssm.TerminateSessionInput, _ ...func(*awsssm.Options)) (*awsssm.TerminateSessionOutput, error) {
	f.called = *in.SessionId
	return &awsssm.TerminateSessionOutput{}, f.err
}

func TestTerminateSession(t *testing.T) {
	id := "user-0123456789abcdef0"
	other := errors.New("connection reset")

	tests := []struct {
		name string
		err  error
		want error
	}{
		{name: "session still open", err: nil, want: nil},
		{
			// This is what SSM answered after a session was left with exit.
			name: "session already ended",
			err: &smithy.GenericAPIError{
				Code:    "ValidationException",
				Message: "Session is not in a valid state",
			},
			want: nil,
		},
		{name: "other failure is reported", err: other, want: other},
		{
			name: "other API error is reported",
			err:  &smithy.GenericAPIError{Code: "InternalServerError", Message: "boom"},
			want: &smithy.GenericAPIError{Code: "InternalServerError", Message: "boom"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeTerminator{err: tc.err}

			got := terminateSession(context.Background(), client, &id)

			if client.called != id {
				t.Fatalf("TerminateSession called with %q, want %q", client.called, id)
			}
			if (got == nil) != (tc.want == nil) {
				t.Fatalf("terminateSession() = %v, want %v", got, tc.want)
			}
			if tc.want != nil && got.Error() != tc.want.Error() {
				t.Fatalf("terminateSession() = %v, want %v", got, tc.want)
			}
		})
	}
}

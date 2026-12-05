package eks

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestParsePresignedURLExpiration(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		want    time.Time
		wantErr string
	}{
		{
			name: "adds the token TTL to the signing time",
			url:  "https://sts.us-east-1.amazonaws.com/?Action=GetCallerIdentity&X-Amz-Date=20260102T030405Z&X-Amz-Expires=60",
			want: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Add(15 * time.Minute),
		},
		{
			name: "crosses midnight",
			url:  "https://sts.example.com/?X-Amz-Date=20261231T235000Z",
			want: time.Date(2027, 1, 1, 0, 5, 0, 0, time.UTC),
		},
		{name: "missing date", url: "https://sts.example.com/?Action=GetCallerIdentity", wantErr: "missing X-Amz-Date"},
		{name: "empty date", url: "https://sts.example.com/?X-Amz-Date=", wantErr: "missing X-Amz-Date"},
		{name: "malformed date", url: "https://sts.example.com/?X-Amz-Date=2026-01-02", wantErr: "parsing X-Amz-Date"},
		{name: "invalid URL", url: "http://[::1", wantErr: "parsing URL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parsePresignedURLExpiration(tc.url)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.Equal(tc.want) {
				t.Errorf("expiration = %s, want %s", got, tc.want)
			}
		})
	}
}

// testConfig returns an AWS config with static fake credentials. Presigning
// is computed locally, so no request is sent.
func testConfig() aws.Config {
	return aws.Config{
		Region:      "us-east-1",
		Credentials: aws.NewCredentialsCache(staticCreds{}),
	}
}

type staticCreds struct{}

func (staticCreds) Retrieve(context.Context) (aws.Credentials, error) {
	return aws.Credentials{
		AccessKeyID:     "AKIAEXAMPLEEXAMPLE01",
		SecretAccessKey: "secretsecretsecretsecretsecretsecret0001",
		SessionToken:    "session-token-example",
		Source:          "test",
	}, nil
}

func TestGenerateToken(t *testing.T) {
	g := NewGetToken("dev", "example-cluster", "us-east-1", true, false)

	token, expiration, err := g.generateToken(context.Background(), testConfig())
	if err != nil {
		t.Fatalf("generateToken: %v", err)
	}

	if !strings.HasPrefix(token, "k8s-aws-v1.") {
		t.Fatalf("token %q does not start with k8s-aws-v1.", token)
	}
	encoded := strings.TrimPrefix(token, "k8s-aws-v1.")
	if strings.ContainsAny(encoded, "=+/") {
		t.Errorf("token payload %q is not unpadded base64url", encoded)
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("token payload is not base64url: %v", err)
	}

	u, err := url.Parse(string(raw))
	if err != nil {
		t.Fatalf("decoded token is not a URL: %v", err)
	}
	if u.Scheme != "https" || u.Host != "sts.us-east-1.amazonaws.com" {
		t.Errorf("presigned URL points at %s://%s", u.Scheme, u.Host)
	}
	q := u.Query()
	if q.Get("Action") != "GetCallerIdentity" {
		t.Errorf("Action = %q, want GetCallerIdentity", q.Get("Action"))
	}
	if q.Get("X-Amz-Expires") != "60" {
		t.Errorf("X-Amz-Expires = %q, want 60", q.Get("X-Amz-Expires"))
	}
	signed := strings.Split(q.Get("X-Amz-SignedHeaders"), ";")
	found := false
	for _, h := range signed {
		if h == "x-k8s-aws-id" {
			found = true
		}
	}
	if !found {
		t.Errorf("x-k8s-aws-id is not among the signed headers %v", signed)
	}
	if q.Get("X-Amz-Signature") == "" {
		t.Error("presigned URL has no signature")
	}

	// The expiration comes from the signing time inside the URL.
	signTime, err := time.Parse("20060102T150405Z", q.Get("X-Amz-Date"))
	if err != nil {
		t.Fatalf("X-Amz-Date: %v", err)
	}
	if want := signTime.Add(15 * time.Minute); !expiration.Equal(want) {
		t.Errorf("expiration = %s, want %s", expiration, want)
	}
}

func TestOutputExecCredential(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = old })

	// 2026-03-04 05:06:07 in a UTC-3 zone must be printed in UTC.
	zone := time.FixedZone("test", -3*60*60)
	exp := time.Date(2026, 3, 4, 5, 6, 7, 0, zone)
	err = NewGetToken("dev", "c", "", false, false).outputExecCredential("k8s-aws-v1.abc", exp)
	_ = w.Close()
	os.Stdout = old
	if err != nil {
		t.Fatalf("outputExecCredential: %v", err)
	}

	out, _ := io.ReadAll(r)
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if got["kind"] != "ExecCredential" || got["apiVersion"] != "client.authentication.k8s.io/v1beta1" {
		t.Errorf("kind/apiVersion = %v / %v", got["kind"], got["apiVersion"])
	}
	status, _ := got["status"].(map[string]any)
	if status["token"] != "k8s-aws-v1.abc" {
		t.Errorf("status.token = %v", status["token"])
	}
	if status["expirationTimestamp"] != "2026-03-04T08:06:07Z" {
		t.Errorf("status.expirationTimestamp = %v, want 2026-03-04T08:06:07Z", status["expirationTimestamp"])
	}
	if _, ok := got["spec"]; !ok {
		t.Error("spec key is missing")
	}
}

package config

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

func TestBuildQuery(t *testing.T) {
	tests := []struct {
		name                                           string
		sel, service, typ, filter, accountFilter, want string
	}{
		{
			name:    "service and type only",
			sel:     "resourceId",
			service: "EC2", typ: "Instance",
			want: "SELECT resourceId WHERE resourceType like 'AWS::EC2::Instance' ",
		},
		{
			name:    "all types of a service",
			sel:     "resourceId, accountId",
			service: "S3", typ: "%",
			want: "SELECT resourceId, accountId WHERE resourceType like 'AWS::S3::%' ",
		},
		{
			name:    "custom filter is appended with and",
			sel:     "resourceId",
			service: "EC2", typ: "Instance",
			filter: "configuration.instanceType = 't3.micro'",
			want:   "SELECT resourceId WHERE resourceType like 'AWS::EC2::Instance' and configuration.instanceType = 't3.micro' ",
		},
		{
			name:    "account filter goes last",
			sel:     "resourceId",
			service: "EC2", typ: "Instance",
			filter:        "awsRegion = 'us-east-1'",
			accountFilter: " AND accountId like '111111111111'",
			want:          "SELECT resourceId WHERE resourceType like 'AWS::EC2::Instance' and awsRegion = 'us-east-1'  AND accountId like '111111111111'",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildQuery(tc.sel, tc.service, tc.typ, tc.filter, tc.accountFilter)
			if got != tc.want {
				t.Errorf("buildQuery() =\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

func TestPrettyResults(t *testing.T) {
	t.Run("documents become one indented array", func(t *testing.T) {
		got := prettyResults([]string{`{"resourceId":"a"}`, `{"resourceId":"b","tags":[]}`})

		var parsed []map[string]any
		if err := json.Unmarshal([]byte(got), &parsed); err != nil {
			t.Fatalf("output is not a JSON array: %v\n%s", err, got)
		}
		if len(parsed) != 2 || parsed[0]["resourceId"] != "a" || parsed[1]["resourceId"] != "b" {
			t.Errorf("parsed = %v", parsed)
		}
		if !strings.Contains(got, "\n  {") {
			t.Errorf("output is not indented with two spaces:\n%s", got)
		}
	})

	t.Run("no results is an empty array", func(t *testing.T) {
		if got := prettyResults(nil); got != "[]" {
			t.Errorf("prettyResults(nil) = %q, want []", got)
		}
	})

	// json.Indent fails on invalid input and its error is dropped, so the
	// caller prints an empty line. This pins the current behaviour.
	t.Run("invalid JSON from the service prints nothing", func(t *testing.T) {
		if got := prettyResults([]string{`{not json`}); got != "" {
			t.Errorf("prettyResults(invalid) = %q, want empty", got)
		}
	})
}

func TestContains(t *testing.T) {
	list := []string{"Instance", "Volume"}
	if !contains(list, "Volume") {
		t.Error("contains(Volume) = false")
	}
	if contains(list, "volume") {
		t.Error("contains is case sensitive, got a match for volume")
	}
	if contains(nil, "Instance") {
		t.Error("contains on nil list = true")
	}
}

// The generator writes the lowercase service name as the key, and the CLI
// subcommands are named after the keys.
func TestAwsServicesTable(t *testing.T) {
	if len(AwsServices) == 0 {
		t.Fatal("AwsServices is empty")
	}
	for key, svc := range AwsServices {
		if key != strings.ToLower(svc.Name) {
			t.Errorf("key %q does not match lowercase name %q", key, svc.Name)
		}
		if len(svc.Types) == 0 {
			t.Errorf("service %q has no types", key)
		}
	}
}

func TestCommandHasOneSubcommandPerServiceInOrder(t *testing.T) {
	cmd := Command()

	want := make([]string, 0, len(AwsServices))
	for k := range AwsServices {
		want = append(want, k)
	}
	sort.Strings(want)

	if len(cmd.Commands) != len(want) {
		t.Fatalf("got %d subcommands, want %d", len(cmd.Commands), len(want))
	}
	for i, sub := range cmd.Commands {
		if sub.Name != want[i] {
			t.Fatalf("subcommand %d = %q, want %q", i, sub.Name, want[i])
		}
	}
}

// An unknown --type is rejected before any credentials are loaded or any AWS
// call is made.
func TestCommandRejectsUnknownType(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var service string
	for k := range AwsServices {
		service = k
		break
	}

	err := Command().Run(context.Background(), []string{"config", service, "--type", "NoSuchType"})
	if err == nil {
		t.Fatal("expected an error for an unknown type")
	}
	if !strings.Contains(err.Error(), "NoSuchType") || !strings.Contains(err.Error(), AwsServices[service].Name) {
		t.Errorf("error %q should name the type and the service", err)
	}
}

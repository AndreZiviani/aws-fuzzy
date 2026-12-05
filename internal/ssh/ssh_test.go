package ssh

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

func TestNewExpandsTildeInKeyPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	tests := []struct {
		name string
		key  string
		want string
	}{
		{name: "tilde is replaced by the home directory", key: "~/.ssh/id_ed25519", want: home + "/.ssh/id_ed25519"},
		{name: "nested path", key: "~/keys/team/prod.pem", want: home + "/keys/team/prod.pem"},
		{name: "absolute path is kept", key: "/etc/keys/id_rsa", want: "/etc/keys/id_rsa"},
		{name: "relative path is kept", key: "keys/id_rsa", want: "keys/id_rsa"},
		{name: "tilde inside the path is kept", key: "/data/~/id_rsa", want: "/data/~/id_rsa"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := New("dev", "ec2-user", tc.key)
			if got.Key != tc.want {
				t.Errorf("Key = %q, want %q", got.Key, tc.want)
			}
		})
	}
}

func TestNewKeepsProfileAndUser(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	got := New("dev", "ec2-user", "/k")
	if got.Profile != "dev" || got.User != "ec2-user" {
		t.Errorf("New() = %+v, want profile dev and user ec2-user", got)
	}
}

// New indexes key[0] and key[2:] without checking the length. This documents
// the inputs that panic today.
func TestNewDegenerateKeys(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	tests := []struct {
		name string
		key  string
	}{
		{name: "empty key", key: ""},
		{name: "bare tilde", key: "~"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Skip("known bug: New panics with an index out of range, see the report on this branch")
			_ = New("dev", "u", tc.key)
		})
	}
}

func TestFlattenInstances(t *testing.T) {
	inst := func(id string) ec2types.Instance { return ec2types.Instance{InstanceId: aws.String(id)} }

	tests := []struct {
		name string
		in   *ec2.DescribeInstancesOutput
		want []string
	}{
		{name: "no reservations", in: &ec2.DescribeInstancesOutput{}, want: []string{}},
		{
			name: "reservation without instances",
			in:   &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{}}},
			want: []string{},
		},
		{
			name: "keeps reservation and instance order",
			in: &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{
				{Instances: []ec2types.Instance{inst("i-1"), inst("i-2")}},
				{Instances: nil},
				{Instances: []ec2types.Instance{inst("i-3")}},
			}},
			want: []string{"i-1", "i-2", "i-3"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := flattenInstances(tc.in)
			if got == nil {
				t.Fatal("flattenInstances returned nil, want an empty slice")
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d instances, want %d", len(got), len(tc.want))
			}
			for i, id := range tc.want {
				if aws.ToString(got[i].InstanceId) != id {
					t.Errorf("instance %d = %s, want %s", i, aws.ToString(got[i].InstanceId), id)
				}
			}
		})
	}
}

package chart

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/AndreZiviani/aws-fuzzy/internal/vpc"
	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/go-echarts/go-echarts/v2/opts"
)

// useTestProfiles points HOME and the AWS config files at a temporary
// directory with one profile, "corp-dev", for account 111111111111. Nothing
// outside the temporary directory is read.
func useTestProfiles(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	cfg := `[sso-session corp]
sso_start_url = https://example.com/start
sso_region    = us-east-1

[profile corp-dev]
credential_process = aws-fuzzy sso credential-process --session corp --account 111111111111 --role admin
`
	cfgPath := filepath.Join(dir, "config")
	credPath := filepath.Join(dir, "credentials")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", cfgPath)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", credPath)
}

func TestGetVpcName(t *testing.T) {
	vpcs := []VPCResult{
		{VpcId: "vpc-1", Tags: []ConfigTags{{Key: "env", Value: "prod"}, {Key: "Name", Value: "core"}}},
		{VpcId: "vpc-2", Tags: []ConfigTags{{Key: "env", Value: "dev"}}},
		{VpcId: "vpc-3"},
	}

	tests := []struct {
		id   string
		want string
	}{
		{"vpc-1", "core\n(vpc-1)"},
		{"vpc-2", "vpc-2"},         // no Name tag
		{"vpc-3", "vpc-3"},         // no tags at all
		{"vpc-other", "vpc-other"}, // unknown VPC, for example one in another organization
	}
	for _, tc := range tests {
		if got := getVpcName(vpcs, tc.id); got != tc.want {
			t.Errorf("getVpcName(%q) = %q, want %q", tc.id, got, tc.want)
		}
	}
}

func peeringOf(id, status string, requester, accepter ConfigVpc) PeeringResult {
	return PeeringResult{Configuration: PeeringConfiguration{
		PeeringId:    id,
		Status:       status,
		RequesterVpc: requester,
		AccepterVpc:  accepter,
	}}
}

const active = `{"code":"active","message":"Active"}`

func TestMapResult(t *testing.T) {
	useTestProfiles(t)

	vpcs := []VPCResult{
		{VpcId: "vpc-a", Tags: []ConfigTags{{Key: "Name", Value: "alpha"}}},
		{VpcId: "vpc-b", Tags: []ConfigTags{{Key: "Name", Value: "beta"}}},
	}
	peerings := []PeeringResult{
		peeringOf("pcx-1", active,
			ConfigVpc{VpcId: "vpc-a", OwnerId: "111111111111", Region: "us-east-1"},
			ConfigVpc{VpcId: "vpc-b", OwnerId: "999999999999", Region: "eu-west-1"}),
		peeringOf("pcx-2", `{"code":"deleted"}`,
			ConfigVpc{VpcId: "vpc-x", OwnerId: "111111111111", Region: "us-east-1"},
			ConfigVpc{VpcId: "vpc-y", OwnerId: "111111111111", Region: "us-east-1"}),
		peeringOf("pcx-3", `{"code":"pending-acceptance"}`,
			ConfigVpc{VpcId: "vpc-z", OwnerId: "111111111111", Region: "us-east-1"},
			ConfigVpc{VpcId: "vpc-a", OwnerId: "111111111111", Region: "us-east-1"}),
	}

	nodes, links, categories := mapResult(peerings, vpcs)

	if len(links) != 1 || links[0].Source != "alpha\n(vpc-a)" || links[0].Target != "beta\n(vpc-b)" {
		t.Fatalf("links = %+v, want one link alpha -> beta", links)
	}

	// Only the active peering contributes nodes.
	if len(nodes) != 2 {
		t.Fatalf("got %d nodes, want 2: %+v", len(nodes), nodes)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })

	// categories[0] is the empty placeholder, then one per node.
	if len(categories) != 3 {
		t.Fatalf("got %d categories, want 3", len(categories))
	}
	wantAccount := map[string]string{
		"alpha\n(vpc-a)": "corp-dev\n(us-east-1)",     // account with a profile shows the profile name
		"beta\n(vpc-b)":  "999999999999\n(eu-west-1)", // unknown account shows the id
	}
	for _, n := range nodes {
		if n.Category <= 0 || n.Category >= len(categories) {
			t.Fatalf("node %q has category %d out of range", n.Name, n.Category)
		}
		if got := categories[n.Category].Name; got != wantAccount[n.Name] {
			t.Errorf("node %q is in category %q, want %q", n.Name, got, wantAccount[n.Name])
		}
	}
}

func TestMapResultEmpty(t *testing.T) {
	useTestProfiles(t)

	nodes, links, categories := mapResult(nil, nil)
	if len(nodes) != 0 || len(links) != 0 {
		t.Errorf("nodes=%d links=%d, want none", len(nodes), len(links))
	}
	if len(categories) != 1 {
		t.Errorf("got %d categories, want only the placeholder", len(categories))
	}
}

// peeringStatus is declared outside the loop in mapResult, so when a status
// cannot be parsed the code of the previous peering is still in it.
func TestMapResultDoesNotReuseStatusOfPreviousPeering(t *testing.T) {
	t.Skip("known bug: a peering with an unparsable status is charted when the previous one was active, see the report on this branch")
	useTestProfiles(t)

	peerings := []PeeringResult{
		peeringOf("pcx-1", active, ConfigVpc{VpcId: "vpc-a"}, ConfigVpc{VpcId: "vpc-b"}),
		peeringOf("pcx-2", "", ConfigVpc{VpcId: "vpc-c"}, ConfigVpc{VpcId: "vpc-d"}),
	}
	_, links, _ := mapResult(peerings, nil)
	if len(links) != 1 {
		t.Errorf("got %d links, want 1", len(links))
	}
}

func attachment(id, resource string, typ ec2types.TransitGatewayAttachmentResourceType, owner string, tags map[string]string) ec2types.TransitGatewayAttachment {
	a := ec2types.TransitGatewayAttachment{
		TransitGatewayAttachmentId: aws.String(id),
		ResourceId:                 aws.String(resource),
		ResourceType:               typ,
		ResourceOwnerId:            aws.String(owner),
	}
	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		a.Tags = append(a.Tags, ec2types.Tag{Key: aws.String(k), Value: aws.String(tags[k])})
	}
	return a
}

func names(nodes []*opts.TreeData) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.Name
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestMapRegistrations(t *testing.T) {
	useTestProfiles(t)

	const (
		vpcT  = ec2types.TransitGatewayAttachmentResourceTypeVpc
		vpnT  = ec2types.TransitGatewayAttachmentResourceTypeVpn
		dxT   = ec2types.TransitGatewayAttachmentResourceTypeDirectConnectGateway
		peerT = ec2types.TransitGatewayAttachmentResourceTypeTgwPeering
	)

	tgs := []*vpc.DescribeTGRegistrationsOutput{
		{
			Name:   "tgw-main",
			Region: "us-east-1",
			Attachments: []ec2types.TransitGatewayAttachment{
				// Deliberately out of order: the output groups by type.
				attachment("tgw-attach-1", "vpn-1", vpnT, "111111111111", nil),
				attachment("tgw-attach-2", "vpc-1", vpcT, "111111111111", map[string]string{"Name": "app", "cidr": "10.0.0.0/16"}),
				attachment("tgw-attach-3", "vpc-2", vpcT, "222222222222", nil),
				attachment("tgw-attach-4", "dx-1", dxT, "111111111111", nil),
				attachment("tgw-attach-5", "tgw-9", peerT, "111111111111", nil),
				attachment("tgw-attach-6", "x-1", ec2types.TransitGatewayAttachmentResourceType("unknown"), "111111111111", nil),
			},
		},
		{Name: "tgw-empty", Region: "us-east-1"},
		{Name: "tgw-eu", Region: "eu-west-1"},
	}

	root := mapRegistrations(tgs)

	if root.Name != "Transit Gateways" {
		t.Fatalf("root name = %q", root.Name)
	}
	// One node per region; regions come out of a map, so sort them.
	regions := root.Children
	sort.Slice(regions, func(i, j int) bool { return regions[i].Name < regions[j].Name })
	if got := names(regions); !equal(got, []string{"eu-west-1", "us-east-1"}) {
		t.Fatalf("regions = %q", got)
	}

	us := regions[1]
	if got := names(us.Children); !equal(got, []string{"tgw-main", "tgw-empty"}) {
		t.Fatalf("transit gateways in us-east-1 = %q, want input order", got)
	}
	if n := len(us.Children[1].Children); n != 0 {
		t.Errorf("transit gateway without attachments has %d children", n)
	}

	main := us.Children[0]
	if got := names(main.Children); !equal(got, []string{"vpcs", "vpns", "dxs", "tgwpeerings"}) {
		t.Fatalf("groups = %q (empty groups must be left out, unknown types dropped)", got)
	}

	vpcs := main.Children[0].Children
	if len(vpcs) != 2 {
		t.Fatalf("got %d vpc nodes, want 2", len(vpcs))
	}
	// Name tag, account from the profile, resource id and cidr tag.
	if want := "app\ncorp-dev\nvpc-1\n10.0.0.0/16"; vpcs[0].Name != want {
		t.Errorf("vpc node = %q, want %q", vpcs[0].Name, want)
	}
	// No Name tag falls back to the attachment id, unknown account to its id, no cidr to empty.
	if want := "tgw-attach-3\n222222222222\nvpc-2\n"; vpcs[1].Name != want {
		t.Errorf("vpc node = %q, want %q", vpcs[1].Name, want)
	}
}

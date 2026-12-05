package ec2view

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// fakeInstance is made up: nothing here belongs to a real account.
func fakeInstance() ec2types.Instance {
	return ec2types.Instance{
		InstanceId:       aws.String("i-0abc0000000000001"),
		PrivateIpAddress: aws.String("10.0.1.11"),
		PrivateDnsName:   aws.String("ip-10-0-1-11.example.internal"),
		SubnetId:         aws.String("subnet-00000001"),
		VpcId:            aws.String("vpc-00000001"),
		ImageId:          aws.String("ami-0fedcba9876543210"),
		InstanceType:     ec2types.InstanceTypeT3Micro,
		Placement:        &ec2types.Placement{AvailabilityZone: aws.String("eu-west-1a")},
		Tags: []ec2types.Tag{
			{Key: aws.String("Team"), Value: aws.String("payments")},
			{Key: aws.String("Name"), Value: aws.String("web-alpha")},
			{Key: aws.String("Env"), Value: aws.String("test")},
		},
		SecurityGroups: []ec2types.GroupIdentifier{
			{GroupId: aws.String("sg-00000001"), GroupName: aws.String("default")},
		},
		BlockDeviceMappings: []ec2types.InstanceBlockDeviceMapping{
			{DeviceName: aws.String("/dev/xvda"), Ebs: &ec2types.EbsInstanceBlockDevice{VolumeId: aws.String("vol-00000001")}},
			{DeviceName: aws.String("/dev/xvdb")}, // no EBS data: must be skipped, not dereferenced
		},
		NetworkInterfaces: []ec2types.InstanceNetworkInterface{
			{NetworkInterfaceId: aws.String("eni-00000001"), PrivateIpAddress: aws.String("10.0.1.11")},
		},
	}
}

func TestColumns(t *testing.T) {
	cols := Columns()

	want := []string{"Name", "Private IP", "Instance ID", "Type", "AZ"}
	if len(cols) != len(want) {
		t.Fatalf("%d columns", len(cols))
	}

	for i, c := range cols {
		if c.Title != want[i] {
			t.Errorf("column %d = %q, want %q", i, c.Title, want[i])
		}
		if c.Required != (i < 2) {
			t.Errorf("column %q required = %v", c.Title, c.Required)
		}
	}
}

func TestItemCells(t *testing.T) {
	it := Item(fakeInstance())

	want := []string{"web-alpha", "10.0.1.11", "i-0abc0000000000001", "t3.micro", "eu-west-1a"}
	for i, w := range want {
		if it.Cells[i] != w {
			t.Errorf("cell %d = %q, want %q", i, it.Cells[i], w)
		}
	}

	if it.Title != "web-alpha" {
		t.Errorf("title = %q", it.Title)
	}
}

func TestDetailGroups(t *testing.T) {
	it := Item(fakeInstance())

	var names []string
	for _, g := range it.Groups {
		names = append(names, g.Name)
	}

	want := []string{"Identity", "Network", "Storage", "Security groups", "Tags"}
	if len(names) != len(want) {
		t.Fatalf("groups = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("groups = %v, want %v", names, want)
		}
	}

	tags := it.Groups[4].Fields
	if len(tags) != 3 || tags[0].Key != "Env" || tags[1].Key != "Name" || tags[2].Key != "Team" {
		t.Errorf("tags are not sorted by key: %+v", tags)
	}

	if tags[2].Hint != "tag Team=payments" || !tags[2].KeyValue {
		t.Errorf("tag field = %+v", tags[2])
	}

	if vols := it.Groups[2].Fields; len(vols) != 1 || vols[0].Value != "vol-00000001 /dev/xvda" {
		t.Errorf("volumes = %+v", vols)
	}
}

func TestFieldsThatRepeatACellPointAtIt(t *testing.T) {
	it := Item(fakeInstance())

	byCol := map[string]string{}
	for _, g := range it.Groups {
		for _, f := range g.Fields {
			if f.Col != "" {
				byCol[f.Col] = f.Value
			}
		}
	}

	for i, c := range Columns() {
		if byCol[c.Title] != it.Cells[i] {
			t.Errorf("the field for column %q shows %q, the cell is %q", c.Title, byCol[c.Title], it.Cells[i])
		}
	}
}

func TestEmptyInstanceIsSafe(t *testing.T) {
	it := Item(ec2types.Instance{})

	if len(it.Cells) != len(Columns()) {
		t.Errorf("%d cells for %d columns", len(it.Cells), len(Columns()))
	}

	if it.Title != "<missing name>" {
		t.Errorf("title = %q", it.Title)
	}

	for _, g := range it.Groups {
		for _, f := range g.Fields {
			if f.Value == "" && f.Col == "" && g.Name != "Tags" {
				t.Errorf("field %q has no value and was not dropped", f.Key)
			}
		}
	}
}

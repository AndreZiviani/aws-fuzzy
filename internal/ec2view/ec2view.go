// Package ec2view turns EC2 instances into what the picker shows: the table
// columns, the details groups and, through them, the text it searches.
package ec2view

import (
	"fmt"
	"sort"
	"strings"

	"github.com/AndreZiviani/aws-fuzzy/internal/common"
	"github.com/AndreZiviani/aws-fuzzy/internal/picker"
	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// Column titles. The details fields refer to them to say which cell they
// repeat.
const (
	colName = "Name"
	colIP   = "Private IP"
	colID   = "Instance ID"
	colType = "Type"
	colZone = "AZ"
)

// Columns are the table columns, in the order they are dropped from the
// right when the terminal is narrow.
func Columns() []picker.Column {
	return []picker.Column{
		{Title: colName, Max: 32, Required: true},
		{Title: colIP, Required: true},
		{Title: colID},
		{Title: colType},
		{Title: colZone},
	}
}

// Name is the Name tag of the instance, or a placeholder.
func Name(i ec2types.Instance) string {
	return common.GetEC2Tag(i.Tags, "Name", "<missing name>")
}

// Item describes one instance for the picker.
func Item(i ec2types.Instance) picker.Item {
	zone := ""
	if i.Placement != nil {
		zone = aws.ToString(i.Placement.AvailabilityZone)
	}

	name := Name(i)

	it := picker.Item{
		Title: name,
		Cells: []string{
			name,
			aws.ToString(i.PrivateIpAddress),
			aws.ToString(i.InstanceId),
			string(i.InstanceType),
			zone,
		},
	}

	lifecycle := "on-demand"
	if i.InstanceLifecycle != "" {
		lifecycle = string(i.InstanceLifecycle)
	}

	state := ""
	if i.State != nil {
		state = string(i.State.Name)
	}

	vpc := "<classic>"
	if i.VpcId != nil {
		vpc = *i.VpcId
	}

	it.Groups = []picker.Group{
		{Name: "Identity", Fields: nonEmpty([]picker.Field{
			{Key: "Name", Value: name, Col: colName},
			{Key: "Instance ID", Value: aws.ToString(i.InstanceId), Col: colID},
			{Key: "Type", Value: string(i.InstanceType), Col: colType},
			{Key: "State", Value: state, NoSearch: true},
			{Key: "Lifecycle", Value: lifecycle, NoSearch: true},
			{Key: "Zone", Value: zone, Col: colZone},
			{Key: "AMI", Value: aws.ToString(i.ImageId), IDPrefixes: []string{"ami-"}},
			{Key: "Key pair", Value: aws.ToString(i.KeyName), NoSearch: true},
		})},
		{Name: "Network", Fields: nonEmpty(append([]picker.Field{
			{Key: "Private IP", Value: aws.ToString(i.PrivateIpAddress), Col: colIP},
			{Key: "Private DNS", Value: aws.ToString(i.PrivateDnsName), NoSearch: true},
			{Key: "Public IP", Value: aws.ToString(i.PublicIpAddress)},
			{Key: "Public DNS", Value: aws.ToString(i.PublicDnsName), NoSearch: true},
			{Key: "VPC", Value: vpc, IDPrefixes: []string{"vpc-"}},
			{Key: "Subnet", Value: aws.ToString(i.SubnetId), IDPrefixes: []string{"subnet-"}},
		}, interfaces(i)...))},
		{Name: "Storage", Fields: nonEmpty(volumes(i))},
		{Name: "Security groups", Fields: securityGroups(i)},
		{Name: "Tags", Fields: tags(i)},
	}

	return it
}

// Items describes every instance.
func Items(instances []ec2types.Instance) []picker.Item {
	out := make([]picker.Item, 0, len(instances))
	for _, i := range instances {
		out = append(out, Item(i))
	}

	return out
}

// Pick asks the user to choose one of the instances and returns its index.
func Pick(instances []ec2types.Instance) (int, error) {
	return picker.Pick(Columns(), Items(instances))
}

// nonEmpty drops the fields that have no value.
func nonEmpty(fields []picker.Field) []picker.Field {
	out := fields[:0]
	for _, f := range fields {
		if f.Value != "" {
			out = append(out, f)
		}
	}

	return out
}

func interfaces(i ec2types.Instance) []picker.Field {
	var out []picker.Field

	for _, n := range i.NetworkInterfaces {
		id := aws.ToString(n.NetworkInterfaceId)
		value := strings.TrimSpace(aws.ToString(n.PrivateIpAddress) + " " + id)
		out = append(out, picker.Field{Key: "Interface", Value: value, Hint: "interface " + value, IDPrefixes: []string{"eni-"}})
	}

	return out
}

func volumes(i ec2types.Instance) []picker.Field {
	var out []picker.Field

	for _, b := range i.BlockDeviceMappings {
		if b.Ebs == nil || b.Ebs.VolumeId == nil {
			continue
		}
		device := aws.ToString(b.DeviceName)
		out = append(out, picker.Field{
			Key:        "Volume",
			Value:      strings.TrimSpace(*b.Ebs.VolumeId + " " + device),
			Hint:       "volume " + *b.Ebs.VolumeId,
			IDPrefixes: []string{"vol-"},
		})
	}

	return out
}

func securityGroups(i ec2types.Instance) []picker.Field {
	var out []picker.Field

	for _, s := range i.SecurityGroups {
		id, name := aws.ToString(s.GroupId), aws.ToString(s.GroupName)
		out = append(out, picker.Field{Key: id, Value: name, KeyValue: true, Hint: fmt.Sprintf("sg %s %s", id, name), IDPrefixes: []string{"sg-"}})
	}

	return out
}

// tags lists the tags sorted by key.
func tags(i ec2types.Instance) []picker.Field {
	sorted := append([]ec2types.Tag(nil), i.Tags...)
	sort.Slice(sorted, func(a, b int) bool { return aws.ToString(sorted[a].Key) < aws.ToString(sorted[b].Key) })

	var out []picker.Field

	for _, t := range sorted {
		k, v := aws.ToString(t.Key), aws.ToString(t.Value)
		out = append(out, picker.Field{Key: k, Value: v, KeyValue: true, Hint: fmt.Sprintf("tag %s=%s", k, v)})
	}

	return out
}

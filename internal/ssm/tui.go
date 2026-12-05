package ssm

import (
	"bytes"
	"fmt"

	"github.com/AndreZiviani/aws-fuzzy/internal/common"
	"github.com/AndreZiviani/aws-fuzzy/internal/picker"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type Instance struct {
	ec2types.Instance
}

func (i Instance) PrintName() string {
	return fmt.Sprintf("%s (%s)", common.GetEC2Tag(i.Tags, "Name", "<missing name>"), aws.ToString(i.PrivateIpAddress))
}

func (i Instance) PrintDetails() string {
	output := bytes.NewBufferString("")

	fmt.Fprintf(output, "Name: %s\n", common.GetEC2Tag(i.Tags, "Name", "<missing name>"))

	fmt.Fprintf(output, "InstanceId: %s\n", *i.InstanceId)

	fmt.Fprintf(output, "PrivateIp: %s\n", *i.PrivateIpAddress)

	fmt.Fprintf(output, "PrivateName: %s\n", *i.PrivateDnsName)

	fmt.Fprintf(output, "PublicName: %s\n", *i.PublicDnsName)

	fmt.Fprintf(output, "Subnet: %s\n", *i.SubnetId)

	fmt.Fprintf(output, "InstanceType: %s\n", i.InstanceType)

	key := "<unknown>"
	if i.KeyName != nil {
		key = *i.KeyName
	}
	fmt.Fprintf(output, "Key: %s\n", key)

	lifecycle := "OnDemand"
	if i.InstanceLifecycle != "" {
		lifecycle = string(i.InstanceLifecycle)
	}
	fmt.Fprintf(output, "Lifecycle: %s\n", lifecycle)

	fmt.Fprintf(output, "Tags:\n")
	for _, t := range i.Tags {
		fmt.Fprintf(output, "  - %s: %s\n", *t.Key, *t.Value)
	}

	fmt.Fprintf(output, "AMI: %s\n", *i.ImageId)

	fmt.Fprintf(output, "BlockDevices:\n")
	for _, b := range i.BlockDeviceMappings {
		if b.Ebs.VolumeId == nil {
			continue
		}
		fmt.Fprintf(output, "  - Id: %s\n", *b.Ebs.VolumeId)
	}

	fmt.Fprintf(output, "Interfaces:\n")
	for _, net := range i.NetworkInterfaces {
		var interfaceid, ip, subnet, vpc string

		if net.NetworkInterfaceId == nil {
			interfaceid = "<unknown>"
		} else {
			interfaceid = *net.NetworkInterfaceId
		}

		if net.PrivateIpAddress == nil {
			ip = "<unknown>"
		} else {
			ip = *net.PrivateIpAddress
		}

		if net.SubnetId == nil {
			subnet = "<unknown>"
		} else {
			subnet = *net.SubnetId
		}

		if net.VpcId == nil {
			vpc = "<classic>"
		} else {
			vpc = *net.VpcId
		}

		fmt.Fprintf(output, "  - Id: %s\n    IP: %s\n    Subnet: %s\n    Vpc: %s\n", interfaceid, ip, subnet, vpc)
	}

	fmt.Fprintf(output, "SGs:\n")
	for _, s := range i.SecurityGroups {
		var groupid, groupname string

		if s.GroupId == nil {
			groupid = "<unknown>"
		} else {
			groupid = *s.GroupId
		}

		if s.GroupName == nil {
			groupname = "<unknown>"
		} else {
			groupname = *s.GroupName
		}

		fmt.Fprintf(output, "  - %s %s\n", groupid, groupname)
	}

	vpc := "<classic>"
	if i.VpcId != nil {
		vpc = *i.VpcId
	}
	fmt.Fprintf(output, "Vpc: %s\n", vpc)

	return output.String()
}

// flattenInstances collapses the reservations of a DescribeInstances response
// into a flat list, so callers can filter it before handing it to the picker.
func flattenInstances(instancesOutput *ec2.DescribeInstancesOutput) []Instance {
	instances := make([]Instance, 0)

	for _, r := range instancesOutput.Reservations {
		for _, i := range r.Instances {
			tmp := Instance{}
			tmp.Instance = i // force ec2type.Instance to be my Instance type, see embedded struct doc
			instances = append(instances, tmp)
		}
	}

	return instances
}

func tui(instances []Instance) (*Instance, error) {
	if len(instances) == 0 {
		return nil, fmt.Errorf("no running SSM-managed instance found")
	}

	entries := make([]picker.Entry, 0, len(instances))
	for _, i := range instances {
		entries = append(entries, picker.Entry{Line: i.PrintName(), Details: i.PrintDetails()})
	}

	idx, err := picker.Pick(entries)
	if err != nil {
		return nil, err
	}

	return &instances[idx], nil
}

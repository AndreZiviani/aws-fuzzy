package ssm

import (
	"fmt"

	"github.com/AndreZiviani/aws-fuzzy/internal/ec2view"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type Instance struct {
	ec2types.Instance
}

// flattenInstances collapses the reservations of a DescribeInstances response
// into a flat list.
func flattenInstances(instancesOutput *ec2.DescribeInstancesOutput) []Instance {
	instances := make([]Instance, 0)

	for _, r := range instancesOutput.Reservations {
		for _, i := range r.Instances {
			// force ec2type.Instance to be my Instance type, see embedded struct doc
			instances = append(instances, Instance{Instance: i})
		}
	}

	return instances
}

func tui(instances []Instance) (*Instance, error) {
	if len(instances) == 0 {
		return nil, fmt.Errorf("no running SSM-managed instance found")
	}

	raw := make([]ec2types.Instance, 0, len(instances))
	for _, i := range instances {
		raw = append(raw, i.Instance)
	}

	idx, err := ec2view.Pick(raw)
	if err != nil {
		return nil, err
	}

	return &instances[idx], nil
}

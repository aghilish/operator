/*
Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	computev1 "github.com/aghilish/operator-repo/api/v1"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

// createEc2Instance creates a new EC2 instance based on the specification
func createEc2Instance(ec2Instance *computev1.EC2instance) (createdInstanceInfo *computev1.CreatedInstanceInfo, err error) {
	l := logf.Log.WithName("createEc2Instance")
	l.Info("=== Starting the creation of the EC2 instance ===",
		"ami", ec2Instance.Spec.AMIId,
		"instanceType", ec2Instance.Spec.InstanceType,
		"region", ec2Instance.Spec.Region)

	// Create the client for the EC2 instance
	ec2Client := awsClient(ec2Instance.Spec.Region)
	if ec2Client == nil {
		err = errors.New("failed to create EC2 client")
		l.Error(err, "Failed to create EC2 client")
		return nil, err
	}

	// Prepare RunInstances input
	runInput := &ec2.RunInstancesInput{
		ImageId:      aws.String(ec2Instance.Spec.AMIId),
		InstanceType: ec2types.InstanceType(ec2Instance.Spec.InstanceType),
		KeyName:      aws.String(ec2Instance.Spec.KeyPair),
		SubnetId:     aws.String(ec2Instance.Spec.Subnet),
		MinCount:     aws.Int32(1),
		MaxCount:     aws.Int32(1),
	}

	l.Info("=== Calling the RunInstances API ===")
	result, err := ec2Client.RunInstances(context.TODO(), runInput)
	if err != nil {
		l.Error(err, "Failed to create EC2 instance")
		return nil, fmt.Errorf("failed to create EC2 instance: %w", err)
	}

	if len(result.Instances) == 0 {
		err = errors.New("no instances returned in RunInstancesOutput")
		l.Error(err, "No instances returned in RunInstancesOutput")
		return nil, err
	}

	instance := result.Instances[0]
	instanceId := derefString(instance.InstanceId)
	l.Info("=== Instance created successfully ===", "instanceID", instanceId)

	// Wait for the instance to be ready
	l.Info("=== Waiting for the instance to be ready ===")
	waiter := ec2.NewInstanceRunningWaiter(ec2Client)
	err = waiter.Wait(context.TODO(), &ec2.DescribeInstancesInput{
		InstanceIds: []string{instanceId},
	}, 3*time.Minute)
	if err != nil {
		l.Error(err, "Failed to wait for the instance to be ready")
		return nil, fmt.Errorf("failed to wait for the instance to be ready: %w", err)
	}

	// Get instance details
	return getInstanceInfo(context.TODO(), ec2Client, instanceId)
}

// getInstanceInfo retrieves current instance information
func getInstanceInfo(ctx context.Context, ec2Client *ec2.Client, instanceId string) (*computev1.CreatedInstanceInfo, error) {
	l := logf.FromContext(ctx)

	describeInput := &ec2.DescribeInstancesInput{
		InstanceIds: []string{instanceId},
	}
	describeResult, err := ec2Client.DescribeInstances(ctx, describeInput)
	if err != nil {
		return nil, fmt.Errorf("failed to describe instance: %w", err)
	}

	if len(describeResult.Reservations) == 0 || len(describeResult.Reservations[0].Instances) == 0 {
		return nil, fmt.Errorf("instance not found: %s", instanceId)
	}

	instance := describeResult.Reservations[0].Instances[0]

	createdInstanceInfo := &computev1.CreatedInstanceInfo{
		InstanceId: derefString(instance.InstanceId),
		PublicIp:   derefString(instance.PublicIpAddress),
		PrivateIp:  derefString(instance.PrivateIpAddress),
		PublicDns:  derefString(instance.PublicDnsName),
		PrivateDns: derefString(instance.PrivateDnsName),
		State:      string(instance.State.Name),
	}

	l.Info("=== Instance information retrieved ===",
		"instanceID", createdInstanceInfo.InstanceId,
		"publicIp", createdInstanceInfo.PublicIp,
		"privateIp", createdInstanceInfo.PrivateIp,
		"publicDns", createdInstanceInfo.PublicDns,
		"privateDns", createdInstanceInfo.PrivateDns,
		"state", createdInstanceInfo.State)

	return createdInstanceInfo, nil
}

// derefString safely dereferences a string pointer, returning "<nil>" if nil
func derefString(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

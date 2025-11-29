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
	"strings"
	"time"

	computev1 "github.com/aghilish/operator-repo/api/v1"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

// detectDrift compares the desired state (spec) with the actual state in AWS
// and returns whether drift was detected, reasons for drift, and any errors.
func detectDrift(ctx context.Context, ec2Instance *computev1.EC2instance) (bool, []string, error) {
	l := logf.FromContext(ctx)
	var driftReasons []string

	if ec2Instance.Status.InstanceId == "" {
		return false, nil, fmt.Errorf("instance ID is empty, cannot detect drift")
	}

	// Create EC2 client
	ec2Client := awsClient(ec2Instance.Spec.Region)
	if ec2Client == nil {
		return false, nil, fmt.Errorf("failed to create EC2 client")
	}

	// Describe the instance to get current state
	describeInput := &ec2.DescribeInstancesInput{
		InstanceIds: []string{ec2Instance.Status.InstanceId},
	}

	describeResult, err := ec2Client.DescribeInstances(ctx, describeInput)
	if err != nil {
		return false, nil, fmt.Errorf("failed to describe instance: %w", err)
	}

	if len(describeResult.Reservations) == 0 || len(describeResult.Reservations[0].Instances) == 0 {
		return false, nil, fmt.Errorf("instance not found: %s", ec2Instance.Status.InstanceId)
	}

	instance := describeResult.Reservations[0].Instances[0]
	l.Info("Comparing desired state with actual state", "InstanceID", ec2Instance.Status.InstanceId)

	// Compare InstanceType
	desiredInstanceType := ec2Instance.Spec.InstanceType
	actualInstanceType := string(instance.InstanceType)
	if desiredInstanceType != "" && desiredInstanceType != actualInstanceType {
		driftReasons = append(driftReasons, fmt.Sprintf("InstanceType mismatch: desired=%s, actual=%s", desiredInstanceType, actualInstanceType))
	}

	// Compare AMI ID
	desiredAMIId := ec2Instance.Spec.AMIId
	actualAMIId := aws.ToString(instance.ImageId)
	if desiredAMIId != "" && desiredAMIId != actualAMIId {
		driftReasons = append(driftReasons, fmt.Sprintf("AMIId mismatch: desired=%s, actual=%s", desiredAMIId, actualAMIId))
	}

	// Compare KeyPair
	desiredKeyPair := ec2Instance.Spec.KeyPair
	actualKeyPair := aws.ToString(instance.KeyName)
	if desiredKeyPair != "" && desiredKeyPair != actualKeyPair {
		driftReasons = append(driftReasons, fmt.Sprintf("KeyPair mismatch: desired=%s, actual=%s", desiredKeyPair, actualKeyPair))
	}

	// Compare Subnet
	desiredSubnet := ec2Instance.Spec.Subnet
	actualSubnet := aws.ToString(instance.SubnetId)
	if desiredSubnet != "" && desiredSubnet != actualSubnet {
		driftReasons = append(driftReasons, fmt.Sprintf("Subnet mismatch: desired=%s, actual=%s", desiredSubnet, actualSubnet))
	}

	// Compare AvailabilityZone
	desiredAZ := ec2Instance.Spec.AvailabilityZone
	actualAZ := aws.ToString(instance.Placement.AvailabilityZone)
	if desiredAZ != "" && desiredAZ != actualAZ {
		driftReasons = append(driftReasons, fmt.Sprintf("AvailabilityZone mismatch: desired=%s, actual=%s", desiredAZ, actualAZ))
	}

	// Compare SecurityGroups
	if len(ec2Instance.Spec.SecurityGroups) > 0 {
		actualSecurityGroups := make(map[string]bool)
		for _, sg := range instance.SecurityGroups {
			actualSecurityGroups[aws.ToString(sg.GroupId)] = true
		}

		for _, desiredSG := range ec2Instance.Spec.SecurityGroups {
			if !actualSecurityGroups[desiredSG] {
				driftReasons = append(driftReasons, fmt.Sprintf("SecurityGroup missing: %s", desiredSG))
			}
		}
	}

	drifted := len(driftReasons) > 0
	return drifted, driftReasons, nil
}

// remediateDrift attempts to fix configuration drift by updating the instance
// to match the desired state. Some changes require instance replacement.
func remediateDrift(ctx context.Context, ec2Instance *computev1.EC2instance, driftReasons []string) (*computev1.CreatedInstanceInfo, error) {
	l := logf.FromContext(ctx)
	l.Info("=== Starting drift remediation ===",
		"InstanceID", ec2Instance.Status.InstanceId,
		"Reasons", driftReasons)

	if ec2Instance.Status.InstanceId == "" {
		return nil, errors.New("instance ID is empty, cannot remediate drift")
	}

	// Create EC2 client
	ec2Client := awsClient(ec2Instance.Spec.Region)
	if ec2Client == nil {
		return nil, errors.New("failed to create EC2 client")
	}

	// Check if remediation requires instance replacement
	requiresReplacement := false
	remediatableInPlace := []string{}

	for _, reason := range driftReasons {
		if strings.Contains(reason, "InstanceType") ||
			strings.Contains(reason, "AMIId") ||
			strings.Contains(reason, "KeyPair") ||
			strings.Contains(reason, "Subnet") ||
			strings.Contains(reason, "AvailabilityZone") {
			requiresReplacement = true
		} else if strings.Contains(reason, "SecurityGroup") {
			remediatableInPlace = append(remediatableInPlace, reason)
		}
	}

	// Handle in-place remediation (SecurityGroups)
	if len(remediatableInPlace) > 0 {
		if err := remediateSecurityGroups(ctx, ec2Client, ec2Instance); err != nil {
			l.Error(err, "Failed to remediate security groups")
			return nil, fmt.Errorf("failed to remediate security groups: %w", err)
		}
		l.Info("Security groups remediated successfully")
	}

	// Handle replacement-required remediation
	if requiresReplacement {
		l.Info("Drift requires instance replacement, terminating existing instance",
			"InstanceID", ec2Instance.Status.InstanceId)

		// Terminate the existing instance
		if err := terminateInstance(ctx, ec2Client, ec2Instance.Status.InstanceId); err != nil {
			return nil, fmt.Errorf("failed to terminate instance: %w", err)
		}

		// Wait for instance to be terminated
		waiter := ec2.NewInstanceTerminatedWaiter(ec2Client)
		err := waiter.Wait(ctx, &ec2.DescribeInstancesInput{
			InstanceIds: []string{ec2Instance.Status.InstanceId},
		}, 5*time.Minute)
		if err != nil {
			return nil, fmt.Errorf("failed to wait for instance termination: %w", err)
		}

		l.Info("Instance terminated, creating new instance with correct configuration")

		// Create new instance with correct configuration
		createdInstanceInfo, err := createEc2Instance(ec2Instance)
		if err != nil {
			return nil, fmt.Errorf("failed to create replacement instance: %w", err)
		}

		l.Info("=== Drift remediated successfully ===", "NewInstanceID", createdInstanceInfo.InstanceId)
		return createdInstanceInfo, nil
	}

	// If only in-place remediation was needed, return current instance info
	l.Info("=== Drift remediated successfully (in-place) ===")
	return getInstanceInfo(ctx, ec2Client, ec2Instance.Status.InstanceId)
}

// remediateSecurityGroups updates the security groups of an existing instance
func remediateSecurityGroups(ctx context.Context, ec2Client *ec2.Client, ec2Instance *computev1.EC2instance) error {
	l := logf.FromContext(ctx)

	if len(ec2Instance.Spec.SecurityGroups) == 0 {
		return nil
	}

	// Get current security groups
	describeInput := &ec2.DescribeInstancesInput{
		InstanceIds: []string{ec2Instance.Status.InstanceId},
	}
	describeResult, err := ec2Client.DescribeInstances(ctx, describeInput)
	if err != nil {
		return fmt.Errorf("failed to describe instance: %w", err)
	}

	if len(describeResult.Reservations) == 0 || len(describeResult.Reservations[0].Instances) == 0 {
		return fmt.Errorf("instance not found: %s", ec2Instance.Status.InstanceId)
	}

	// Modify instance attributes
	modifyInput := &ec2.ModifyInstanceAttributeInput{
		InstanceId: aws.String(ec2Instance.Status.InstanceId),
		Groups:     ec2Instance.Spec.SecurityGroups,
	}

	l.Info("Modifying security groups",
		"InstanceID", ec2Instance.Status.InstanceId,
		"SecurityGroups", ec2Instance.Spec.SecurityGroups)
	_, err = ec2Client.ModifyInstanceAttribute(ctx, modifyInput)
	if err != nil {
		return fmt.Errorf("failed to modify instance security groups: %w", err)
	}

	return nil
}

// terminateInstance terminates an EC2 instance
func terminateInstance(ctx context.Context, ec2Client *ec2.Client, instanceId string) error {
	l := logf.FromContext(ctx)
	l.Info("Terminating instance", "InstanceID", instanceId)

	terminateInput := &ec2.TerminateInstancesInput{
		InstanceIds: []string{instanceId},
	}

	_, err := ec2Client.TerminateInstances(ctx, terminateInput)
	if err != nil {
		return fmt.Errorf("failed to terminate instance: %w", err)
	}

	return nil
}

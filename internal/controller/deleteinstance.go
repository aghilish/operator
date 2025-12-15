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
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

// deleteEc2Instance deletes an EC2 instance based on the instance ID from status
func deleteEc2Instance(ctx context.Context, ec2Instance *computev1.EC2instance) error {
	l := logf.FromContext(ctx)

	// Check if instance ID exists in status
	if ec2Instance.Status.InstanceId == "" {
		l.Info("No instance ID found in status, instance may not have been created")
		return nil
	}

	instanceId := ec2Instance.Status.InstanceId
	l.Info("=== Starting the deletion of the EC2 instance ===", "instanceID", instanceId, "region", ec2Instance.Spec.Region)

	// Create the client for the EC2 instance
	ec2Client := awsClient(ec2Instance.Spec.Region)
	if ec2Client == nil {
		err := errors.New("failed to create EC2 client")
		l.Error(err, "Failed to create EC2 client")
		return err
	}

	// First, check if the instance exists and get its current state
	describeInput := &ec2.DescribeInstancesInput{
		InstanceIds: []string{instanceId},
	}
	describeResult, err := ec2Client.DescribeInstances(ctx, describeInput)
	if err != nil {
		l.Error(err, "Failed to describe instance before deletion", "instanceID", instanceId)
		return fmt.Errorf("failed to describe instance: %w", err)
	}

	// Check if instance exists
	if len(describeResult.Reservations) == 0 || len(describeResult.Reservations[0].Instances) == 0 {
		l.Info("Instance not found, may have been already deleted", "instanceID", instanceId)
		return nil
	}

	instance := describeResult.Reservations[0].Instances[0]
	currentState := string(instance.State.Name)
	l.Info("Current instance state", "instanceID", instanceId, "state", currentState)

	// If instance is already terminated or shutting down, nothing to do
	if currentState == "terminated" {
		l.Info("Instance is already terminated", "instanceID", instanceId)
		return nil
	}

	// Terminate the instance
	terminateInput := &ec2.TerminateInstancesInput{
		InstanceIds: []string{instanceId},
	}

	l.Info("=== Calling the TerminateInstances API ===", "instanceID", instanceId)
	_, err = ec2Client.TerminateInstances(ctx, terminateInput)
	if err != nil {
		l.Error(err, "Failed to terminate EC2 instance", "instanceID", instanceId)
		return fmt.Errorf("failed to terminate EC2 instance: %w", err)
	}

	l.Info("=== Instance termination initiated successfully ===", "instanceID", instanceId)

	// Wait for the instance to be terminated
	l.Info("=== Waiting for the instance to be terminated ===", "instanceID", instanceId)
	waiter := ec2.NewInstanceTerminatedWaiter(ec2Client)
	err = waiter.Wait(ctx, &ec2.DescribeInstancesInput{
		InstanceIds: []string{instanceId},
	}, 5*time.Minute)
	if err != nil {
		l.Error(err, "Failed to wait for the instance to be terminated", "instanceID", instanceId)
		return fmt.Errorf("failed to wait for the instance to be terminated: %w", err)
	}

	l.Info("=== Instance terminated successfully ===", "instanceID", instanceId)
	return nil
}

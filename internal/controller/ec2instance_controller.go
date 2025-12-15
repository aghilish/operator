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

	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	computev1 "github.com/aghilish/operator-repo/api/v1"
)

// EC2instanceReconciler reconciles a EC2instance object
type EC2instanceReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=compute.cloud.com,resources=ec2instances,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=compute.cloud.com,resources=ec2instances/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=compute.cloud.com,resources=ec2instances/finalizers,verbs=update

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the EC2instance object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.20.4/pkg/reconcile
func (r *EC2instanceReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	l := logf.FromContext(ctx)
	l.Info("===Reconcile loop started===", "namespace", req.NamespacedName.Namespace, "name", req.NamespacedName.Name)

	ec2Instance := &computev1.EC2instance{}
	if err := r.Get(ctx, req.NamespacedName, ec2Instance); err != nil {
		if errors.IsNotFound(err) {
			l.Info("EC2 instance deleted, No Need to Reconcile")
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// Check if the deletionTimestamp is not zero and instance is being deleted
	if !ec2Instance.DeletionTimestamp.IsZero() {
		l.Info("Instance has deletion timestamp, handling deletion", "instanceID", ec2Instance.Status.InstanceId)

		// Delete the EC2 instance
		err := deleteEc2Instance(ctx, ec2Instance)
		if err != nil {
			l.Error(err, "Failed to delete EC2 instance")
			return ctrl.Result{}, err
		}

		// Remove the finalizer to allow Kubernetes to delete the resource
		finalizerName := "ec2instance.compute.cloud.com"
		if contains(ec2Instance.Finalizers, finalizerName) {
			ec2Instance.Finalizers = remove(ec2Instance.Finalizers, finalizerName)
			if err := r.Update(ctx, ec2Instance); err != nil {
				l.Error(err, "Failed to remove finalizer")
				return ctrl.Result{}, err
			}
			l.Info("Finalizer removed successfully")
		}

		l.Info("EC2 instance deletion completed successfully")
		return ctrl.Result{}, nil
	}

	// Drift detection after checking if instance is already created
	if ec2Instance.Status.InstanceId != "" {
		l.Info("Requested object is already created, not creating again", "InstanceID", ec2Instance.Status.InstanceId)

		drifted, driftReasons, driftErr := detectDrift(ctx, ec2Instance)
		if driftErr != nil {
			l.Error(driftErr, "Failed to detect drift", "InstanceID", ec2Instance.Status.InstanceId)
			return ctrl.Result{}, driftErr
		}
		if drifted {
			l.Info("Configuration drift detected for EC2 instance", "InstanceID", ec2Instance.Status.InstanceId, "Reasons", driftReasons)
			ec2Instance.Status.State = "Drifted"
			if err := r.Status().Update(ctx, ec2Instance); err != nil {
				l.Error(err, "Failed to update EC2instance status after drift detection")
				return ctrl.Result{}, err
			}

			// Remediate the drift
			remediatedInstanceInfo, remediateErr := remediateDrift(ctx, ec2Instance, driftReasons)
			if remediateErr != nil {
				l.Error(remediateErr, "Failed to remediate drift", "InstanceID", ec2Instance.Status.InstanceId)
				return ctrl.Result{}, remediateErr
			}

			// Update status with remediated instance information
			if remediatedInstanceInfo != nil {
				ec2Instance.Status.InstanceId = remediatedInstanceInfo.InstanceId
				ec2Instance.Status.PublicIp = remediatedInstanceInfo.PublicIp
				ec2Instance.Status.PrivateIp = remediatedInstanceInfo.PrivateIp
				ec2Instance.Status.PublicDns = remediatedInstanceInfo.PublicDns
				ec2Instance.Status.PrivateDns = remediatedInstanceInfo.PrivateDns
				ec2Instance.Status.State = remediatedInstanceInfo.State
				if err := r.Status().Update(ctx, ec2Instance); err != nil {
					l.Error(err, "Failed to update EC2instance status after remediation")
					return ctrl.Result{}, err
				}
				l.Info("=== Drift remediated and status updated ===", "InstanceID", remediatedInstanceInfo.InstanceId)
			}
		} else {
			l.Info("No configuration drift detected for EC2 instance", "InstanceID", ec2Instance.Status.InstanceId)
		}

		return ctrl.Result{}, nil
	}
	if ec2Instance.Status.InstanceId != "" {
		l.Info("Requested object is already created, not creating again", "InstanceID", ec2Instance.Status.InstanceId)
		return ctrl.Result{}, nil
	}

	l.Info("Creating EC2 instance")
	l.Info("===ABOUT TO ADD FINALIZER===")
	ec2Instance.Finalizers = append(ec2Instance.Finalizers, "ec2instance.compute.cloud.com")
	if err := r.Update(ctx, ec2Instance); err != nil {
		l.Error(err, "Failed to add finalizer")
		return ctrl.Result{}, err
	}
	l.Info("===FINALIZER ADDED===")
	l.Info("===Continuing with the creation of the EC2 instance in Current Reconcile===")

	createdInstanceInfo, err := createEc2Instance(ec2Instance)
	if err != nil {
		l.Error(err, "Failed to create EC2 instance")
		return ctrl.Result{}, err
	}
	l.Info("===EC2 instance created successfully===", "InstanceID", createdInstanceInfo.InstanceId)

	l.Info("===Updating the status of the EC2 instance===", "InstanceID", createdInstanceInfo.InstanceId, "State", createdInstanceInfo.State)
	ec2Instance.Status.InstanceId = createdInstanceInfo.InstanceId
	ec2Instance.Status.PublicIp = createdInstanceInfo.PublicIp
	ec2Instance.Status.PrivateIp = createdInstanceInfo.PrivateIp
	ec2Instance.Status.PublicDns = createdInstanceInfo.PublicDns
	ec2Instance.Status.PrivateDns = createdInstanceInfo.PrivateDns
	ec2Instance.Status.State = createdInstanceInfo.State
	if err := r.Status().Update(ctx, ec2Instance); err != nil {
		l.Error(err, "Failed to update the status of the EC2 instance")
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *EC2instanceReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&computev1.EC2instance{}).
		Named("ec2instance").
		Complete(r)
}

// contains checks if a string slice contains a specific string
func contains(slice []string, str string) bool {
	for _, item := range slice {
		if item == str {
			return true
		}
	}
	return false
}

// remove removes a string from a string slice
func remove(slice []string, str string) []string {
	var result []string
	for _, item := range slice {
		if item != str {
			result = append(result, item)
		}
	}
	return result
}

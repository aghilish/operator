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

package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// EDIT THIS FILE!  THIS IS SCAFFOLDING FOR YOU TO OWN!
// NOTE: json tags are required.  Any new fields you add must have json tags for the fields to be serialized.

// EC2instanceSpec defines the desired state of EC2instance.
type EC2instanceSpec struct {
	// INSERT ADDITIONAL SPEC FIELDS - desired state of cluster
	// Important: Run "make" to regenerate code after modifying this file
	InstanceType     string        `json:"instanceType"`
	AMIId            string        `json:"amiId"`
	Region           string        `json:"region"`
	AvailabilityZone string        `json:"availabilityZone,omitempty"`
	KeyPair          string        `json:"keyPair,omitempty"`
	SecurityGroups   []string      `json:"securityGroups,omitempty"`
	Subnet           string        `json:"subnet,omitempty"`
	UserData         string        `json:"userData,omitempty"`
	Tags             []string      `json:"tags,omitempty"`
	Storage          StorageConfig `json:"storage,omitempty"`
	AssocitePublicIP bool          `json:"associtePublicIP,omitempty"`
}

type StorageConfig struct {
	RootVolume        VolumeConfig   `json:"rootVolume,omitempty"`
	AdditionalVolumes []VolumeConfig `json:"additionalVolumes,omitempty"`
}

type VolumeConfig struct {
	Size       int    `json:"volumeSize"`
	Type       string `json:"volumeType,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	Encrypted  bool   `json:"encrypted,omitempty"`
}

// EC2instanceStatus defines the observed state of EC2instance.
type EC2instanceStatus struct {
	// INSERT ADDITIONAL STATUS FIELD - define observed state of cluster
	// Important: Run "make" to regenerate code after modifying this file
	State      string `json:"state,omitempty"`
	InstanceId string `json:"instanceId,omitempty"`
	PublicIp   string `json:"publicIp,omitempty"`
	PrivateIp  string `json:"privateIp,omitempty"`
	PublicDns  string `json:"publicDns,omitempty"`
	PrivateDns string `json:"privateDns,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status

// EC2instance is the Schema for the ec2instances API.
type EC2instance struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   EC2instanceSpec   `json:"spec,omitempty"`
	Status EC2instanceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// EC2instanceList contains a list of EC2instance.
type EC2instanceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []EC2instance `json:"items"`
}

type CreatedInstanceInfo struct {
	InstanceId string `json:"instanceId,omitempty"`
	PublicIp   string `json:"publicIp,omitempty"`
	PrivateIp  string `json:"privateIp,omitempty"`
	PublicDns  string `json:"publicDns,omitempty"`
	PrivateDns string `json:"privateDns,omitempty"`
	State      string `json:"state,omitempty"`
}

func init() {
	SchemeBuilder.Register(&EC2instance{}, &EC2instanceList{})
}

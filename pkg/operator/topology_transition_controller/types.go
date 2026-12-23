package topology_transition_controller

import (
	"fmt"

	configv1 "github.com/openshift/api/config/v1"
	configlistersv1 "github.com/openshift/client-go/config/listers/config/v1"
	machineconfigv1listers "github.com/openshift/client-go/machineconfiguration/listers/machineconfiguration/v1"
	operatorv1listers "github.com/openshift/client-go/operator/listers/operator/v1"
	"github.com/openshift/library-go/pkg/operator/v1helpers"
	appsv1listers "k8s.io/client-go/listers/apps/v1"
	corev1listers "k8s.io/client-go/listers/core/v1"
)

const (
	minWorkerCapableNodes = 2
)

// TransitionValidatorFunc defines validation functions for transitions
type TransitionValidatorFunc func() error

// PreflightCheck pairs a validator with its stable evaluation condition type.
type PreflightCheck struct {
	Type     string
	Validate TransitionValidatorFunc
}

// PostTransitionCheck pairs a post-transition validator with a stable,
// user-visible name. While the check fails, the name and the validator's
// error are published in the Infrastructure TopologyTransitionCompleted
// condition message.
type PostTransitionCheck struct {
	Name     string
	Validate TransitionValidatorFunc
}

// clusterStateReadError distinguishes unreadable state from a known unmet prerequisite.
type clusterStateReadError struct {
	err error
}

// Error returns the underlying cluster-state read failure message.
func (e *clusterStateReadError) Error() string { return e.err.Error() }

// Unwrap exposes the underlying read error for error matching.
func (e *clusterStateReadError) Unwrap() error { return e.err }

// TransitionDescriptor describes a topology transition with its source/target
// state, per-transition validation functions, and a status updater. From
// matches against the current Infrastructure status, To matches against the
// desired Infrastructure spec. Zero-value fields act as wildcards in both
// matchers. Name uniquely identifies the transition and is stored in the
// Progressing condition's Reason so that checkClusterReconciliation can
// look up the correct descriptor after the status update has been applied.
// TransitionValidators are the named post-transition checks that must all
// pass before the transition is reported complete.
type TransitionDescriptor struct {
	Name                 string
	From                 configv1.InfrastructureStatus
	To                   configv1.InfrastructureSpec
	PreflightValidators  []PreflightCheck
	UpdateStatus         func(infra *configv1.Infrastructure)
	TransitionValidators []PostTransitionCheck
}

type TransitionValidationListers struct {
	NodeLister                         corev1listers.NodeLister
	EtcdConfigMapLister                corev1listers.ConfigMapNamespaceLister
	EtcdLister                         operatorv1listers.EtcdLister
	KubeAPIServerLister                operatorv1listers.KubeAPIServerLister
	OpenShiftAPIServerDeploymentLister appsv1listers.DeploymentNamespaceLister
	IngressControllerLister            operatorv1listers.IngressControllerNamespaceLister
	MachineConfigLister                machineconfigv1listers.MachineConfigLister
	MachineConfigPoolLister            machineconfigv1listers.MachineConfigPoolLister
	OperatorClient                     v1helpers.OperatorClient

	// Infrastructure transition listers
	ClusterVersionLister          configlistersv1.ClusterVersionLister
	ImageRegistryDeploymentLister appsv1listers.DeploymentNamespaceLister
	ConsoleDeploymentLister       appsv1listers.DeploymentNamespaceLister
	MonitoringStatefulSetLister   appsv1listers.StatefulSetNamespaceLister
}

// buildSupportedTransitions returns the set of permitted topology transitions
// with validators wired to the necessary tools for accessing cluster information.
func buildSupportedTransitions(listers TransitionValidationListers) []TransitionDescriptor {
	return []TransitionDescriptor{
		// SNO to HA Compact on platformType: None
		{
			Name: "SNOToHACompact",
			From: configv1.InfrastructureStatus{
				ControlPlaneTopology:   configv1.SingleReplicaTopologyMode,
				InfrastructureTopology: configv1.SingleReplicaTopologyMode,
				PlatformStatus:         &configv1.PlatformStatus{Type: configv1.NonePlatformType},
			},
			To: configv1.InfrastructureSpec{
				ControlPlaneTopology:   configv1.HighlyAvailableTopologyMode,
				InfrastructureTopology: configv1.HighlyAvailableTopologyMode,
			},
			PreflightValidators: []PreflightCheck{
				{Type: "ControlPlaneNodeCountSatisfied", Validate: validateControlPlaneNodeCount(3, listers.NodeLister)},
				{Type: "InfrastructureNodeCountSatisfied", Validate: validateExactInfrastructureNodeCount(0, listers.NodeLister)},
				{Type: "ControlPlaneNodesSchedulable", Validate: validateControlPlaneNodesSchedulable(3, listers.NodeLister)},
				{Type: "ControlPlaneNodesReady", Validate: validateControlPlaneNodesReady(3, listers.NodeLister)},
				{Type: "ControlPlaneNodesAreWorkers", Validate: validateControlPlaneNodesAreWorkers(3, listers.NodeLister)},
				{Type: "EtcdQuorumAvailable", Validate: validateEtcdQuorum(listers.EtcdLister)},
				{Type: "EtcdNotProgressing", Validate: validateEtcdNotProgressing(listers.EtcdLister)},
				{Type: "EtcdVotingMembersSatisfied", Validate: validateEtcdVotingMembers(3, listers.EtcdConfigMapLister)},
			},
			UpdateStatus: func(infra *configv1.Infrastructure) {
				infra.Status.ControlPlaneTopology = configv1.HighlyAvailableTopologyMode
				infra.Status.InfrastructureTopology = configv1.HighlyAvailableTopologyMode
			},
			TransitionValidators: []PostTransitionCheck{
				{Name: "ControlPlaneNodesSchedulable", Validate: validateControlPlaneNodesSchedulable(3, listers.NodeLister)},
				{Name: "ControlPlaneNodesReady", Validate: validateControlPlaneNodesReady(3, listers.NodeLister)},
				{Name: "WorkerNodesReady", Validate: validateWorkerNodesReady(2, listers.NodeLister)},
				{Name: "EtcdQuorumAvailable", Validate: validateEtcdQuorum(listers.EtcdLister)},
				{Name: "EtcdNotProgressing", Validate: validateEtcdNotProgressing(listers.EtcdLister)},
				{Name: "EtcdVotingMembersSatisfied", Validate: validateEtcdVotingMembers(3, listers.EtcdConfigMapLister)},
				{Name: "DnsmasqMachineConfigRemoved", Validate: validateMachineConfigNotPresent("50-master-dnsmasq-configuration", listers.MachineConfigLister)},
				{Name: "MasterRenderedConfigUpdated", Validate: validateNewRenderedMasterConfig(listers.MachineConfigLister, listers.OperatorClient)},
				{Name: "WorkerRenderedConfigUpdated", Validate: validateNewRenderedWorkerConfig(listers.MachineConfigLister, listers.OperatorClient)},
				{Name: "MasterMachineConfigPoolReady", Validate: validateMachineConfigPoolReadyCount(3, listers.MachineConfigPoolLister)},
				{Name: "IngressRoutersAvailable", Validate: validateIngressRouterCount(2, listers.IngressControllerLister)},
				{Name: "KubeAPIServerNodesSatisfied", Validate: validateKubeAPIServerNodeCount(3, listers.KubeAPIServerLister)},
				{Name: "OpenShiftAPIServerReplicasReady", Validate: validateOpenShiftAPIServerReadyReplicas(3, listers.OpenShiftAPIServerDeploymentLister)},
			},
		},
		// Infrastructure SingleReplica to HighlyAvailable
		// Requires HA control plane and sufficient worker-capable nodes.
		{
			Name: "InfrastructureSingleToHA",
			From: configv1.InfrastructureStatus{
				ControlPlaneTopology:   configv1.HighlyAvailableTopologyMode,
				InfrastructureTopology: configv1.SingleReplicaTopologyMode,
				PlatformStatus:         &configv1.PlatformStatus{Type: configv1.NonePlatformType},
			},
			To: configv1.InfrastructureSpec{
				InfrastructureTopology: configv1.HighlyAvailableTopologyMode,
			},
			PreflightValidators: []PreflightCheck{
				{Type: "WorkerCapableNodeCountSatisfied", Validate: validateWorkerCapableNodeCount(minWorkerCapableNodes, listers.NodeLister)},
				{Type: "WorkerCapableNodesReady", Validate: validateWorkerCapableNodesReady(minWorkerCapableNodes, listers.NodeLister)},
			},
			UpdateStatus: func(infra *configv1.Infrastructure) {
				infra.Status.InfrastructureTopology = configv1.HighlyAvailableTopologyMode
			},
			TransitionValidators: []PostTransitionCheck{
				{Name: "WorkerCapableNodesReady", Validate: validateWorkerCapableNodesReady(minWorkerCapableNodes, listers.NodeLister)},
				{Name: "IngressRoutersAvailable", Validate: whenCapabilityEnabled(configv1.ClusterVersionCapabilityIngress, listers.ClusterVersionLister,
					validateIngressRouterCount(minWorkerCapableNodes, listers.IngressControllerLister))},
				{Name: "ImageRegistryReplicasReady", Validate: whenCapabilityEnabled(configv1.ClusterVersionCapabilityImageRegistry, listers.ClusterVersionLister,
					validateImageRegistryIfScaled(minWorkerCapableNodes, listers.ImageRegistryDeploymentLister))},
				{Name: "ConsoleReplicasReady", Validate: whenCapabilityEnabled(configv1.ClusterVersionCapabilityConsole, listers.ClusterVersionLister,
					validateDeploymentReadyReplicas("console", minWorkerCapableNodes, listers.ConsoleDeploymentLister))},
				{Name: "PrometheusReplicasReady", Validate: whenWorkloadExists(validateStatefulSetReadyReplicas("prometheus-k8s", minWorkerCapableNodes, listers.MonitoringStatefulSetLister))},
				{Name: "AlertmanagerReplicasReady", Validate: whenWorkloadExists(validateStatefulSetReadyReplicas("alertmanager-main", minWorkerCapableNodes, listers.MonitoringStatefulSetLister))},
			},
		},
	}
}

// isTopologyChangeRequested reports whether desired is explicitly set (non-empty) and
// differs from current.
func isTopologyChangeRequested(desired, current configv1.TopologyMode) bool {
	return desired != "" && desired != current
}

// matchesStatus returns true if every non-zero field in descriptor equals
// the corresponding field in actual. Zero-value fields are skipped.
func matchesStatus(descriptor, actual configv1.InfrastructureStatus) bool {
	if isTopologyChangeRequested(descriptor.ControlPlaneTopology, actual.ControlPlaneTopology) {
		return false
	}

	if isTopologyChangeRequested(descriptor.InfrastructureTopology, actual.InfrastructureTopology) {
		return false
	}

	if descriptor.PlatformStatus != nil && descriptor.PlatformStatus.Type != "" {
		if actual.PlatformStatus == nil || descriptor.PlatformStatus.Type != actual.PlatformStatus.Type {
			return false
		}
	}

	return true
}

// matchesSpec returns true if every non-zero field in descriptor equals
// the corresponding field in actual. Zero-value fields are skipped.
func matchesSpec(descriptor, actual configv1.InfrastructureSpec) bool {
	if isTopologyChangeRequested(descriptor.ControlPlaneTopology, actual.ControlPlaneTopology) {
		return false
	}
	if isTopologyChangeRequested(descriptor.InfrastructureTopology, actual.InfrastructureTopology) {
		return false
	}
	return true
}

// findTransitionByName returns the descriptor with the given name, or nil.
func findTransitionByName(name string, transitions []TransitionDescriptor) *TransitionDescriptor {
	for i := range transitions {
		if transitions[i].Name == name {
			return &transitions[i]
		}
	}
	return nil
}

// findTransition returns the TransitionDescriptor matching the current
// Infrastructure state, or an error if no supported transition matches.
func findTransition(infra *configv1.Infrastructure, transitions []TransitionDescriptor) (*TransitionDescriptor, error) {
	for i := range transitions {
		transition := &transitions[i]
		if matchesStatus(transition.From, infra.Status) && matchesSpec(transition.To, infra.Spec) {
			return transition, nil
		}
	}

	platformType := configv1.PlatformType("Unknown")
	if infra.Status.PlatformStatus != nil {
		platformType = infra.Status.PlatformStatus.Type
	}
	specCP := infra.Spec.ControlPlaneTopology
	if specCP == "" {
		specCP = infra.Status.ControlPlaneTopology
	}
	specInfra := infra.Spec.InfrastructureTopology
	if specInfra == "" {
		specInfra = infra.Status.InfrastructureTopology
	}
	return nil, fmt.Errorf("transition from {controlPlane=%s, infrastructure=%s, platform=%s} to {controlPlane=%s, infrastructure=%s} is not supported",
		infra.Status.ControlPlaneTopology, infra.Status.InfrastructureTopology,
		platformType, specCP, specInfra)
}

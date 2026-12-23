package topology_transition_controller

import (
	"fmt"
	"testing"
	"time"

	configv1 "github.com/openshift/api/config/v1"
	machineconfigurationv1 "github.com/openshift/api/machineconfiguration/v1"
	operatorv1 "github.com/openshift/api/operator/v1"
	configfakeclient "github.com/openshift/client-go/config/clientset/versioned/fake"
	configlistersv1 "github.com/openshift/client-go/config/listers/config/v1"
	machineconfigv1listers "github.com/openshift/client-go/machineconfiguration/listers/machineconfiguration/v1"
	operatorv1listers "github.com/openshift/client-go/operator/listers/operator/v1"
	"github.com/openshift/library-go/pkg/controller/factory"
	"github.com/openshift/library-go/pkg/operator/events"
	"github.com/openshift/library-go/pkg/operator/v1helpers"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	appsv1listers "k8s.io/client-go/listers/apps/v1"
	corev1listers "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"
	clocktesting "k8s.io/utils/clock/testing"
)

func newTestSyncContext() factory.SyncContext {
	return factory.NewSyncContext(
		"TopologyTransitionController",
		events.NewInMemoryRecorder(
			"TopologyTransitionController",
			clocktesting.NewFakePassiveClock(time.Now()),
		),
	)
}

func newTestInfra(specTopology, statusTopology, statusInfraTopology configv1.TopologyMode, platformType configv1.PlatformType) *configv1.Infrastructure {
	infra := &configv1.Infrastructure{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		Status: configv1.InfrastructureStatus{
			ControlPlaneTopology:   statusTopology,
			InfrastructureTopology: statusInfraTopology,
		},
	}
	if specTopology != "" {
		infra.Spec.ControlPlaneTopology = specTopology
	}
	if platformType != "" {
		infra.Status.PlatformStatus = &configv1.PlatformStatus{Type: platformType}
	}
	return infra
}

func newTestInfraWithInfraSpec(specInfraTopology, statusCPTopology, statusInfraTopology configv1.TopologyMode, platformType configv1.PlatformType) *configv1.Infrastructure {
	infra := &configv1.Infrastructure{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		Spec: configv1.InfrastructureSpec{
			InfrastructureTopology: specInfraTopology,
		},
		Status: configv1.InfrastructureStatus{
			ControlPlaneTopology:   statusCPTopology,
			InfrastructureTopology: statusInfraTopology,
		},
	}
	if platformType != "" {
		infra.Status.PlatformStatus = &configv1.PlatformStatus{Type: platformType}
	}
	return infra
}

func newTestControlPlaneNode(name string, unschedulable bool) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/control-plane": "",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: unschedulable,
		},
	}
}

func newTestControlPlaneNodeWithConditions(name string, unschedulable bool, conditions []corev1.NodeCondition) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/control-plane": "",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: unschedulable,
		},
		Status: corev1.NodeStatus{
			Conditions: conditions,
		},
	}
}

func readyNodeCondition() []corev1.NodeCondition {
	return []corev1.NodeCondition{
		{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
	}
}

func notReadyNodeCondition() []corev1.NodeCondition {
	return []corev1.NodeCondition{
		{Type: corev1.NodeReady, Status: corev1.ConditionFalse},
	}
}

func newTestLegacyMasterNode(name string, unschedulable bool) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/master": "",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: unschedulable,
		},
	}
}

func newTestLegacyMasterNodeWithConditions(name string, unschedulable bool, conditions []corev1.NodeCondition) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/master": "",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: unschedulable,
		},
		Status: corev1.NodeStatus{
			Conditions: conditions,
		},
	}
}

func newTestWorkerNode(name string) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/worker": "",
			},
		},
	}
}

func newTestWorkerNodeWithConditions(name string, conditions []corev1.NodeCondition) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/worker": "",
			},
		},
		Status: corev1.NodeStatus{
			Conditions: conditions,
		},
	}
}

func newWorkerNodeUnschedulable(name string) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/worker": "",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: true,
		},
		Status: corev1.NodeStatus{
			Conditions: readyNodeCondition(),
		},
	}
}

func newTestDualRoleNode(name string, unschedulable bool) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/control-plane": "",
				"node-role.kubernetes.io/worker":        "",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: unschedulable,
		},
	}
}

func newTestDualRoleNodeWithConditions(name string, unschedulable bool, conditions []corev1.NodeCondition) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/control-plane": "",
				"node-role.kubernetes.io/worker":        "",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: unschedulable,
		},
		Status: corev1.NodeStatus{
			Conditions: conditions,
		},
	}
}

func newTestLegacyMasterNodeWithWorkerLabel(name string, unschedulable bool) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"node-role.kubernetes.io/master": "",
				"node-role.kubernetes.io/worker": "",
			},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: unschedulable,
		},
	}
}

func newTestEtcdEndpointsConfigMap(memberCount int) *corev1.ConfigMap {
	data := map[string]string{}
	for i := 0; i < memberCount; i++ {
		data[fmt.Sprintf("member-%d", i)] = fmt.Sprintf("10.0.0.%d", i+1)
	}
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      etcdEndpointsConfigMapName,
			Namespace: etcdNamespace,
		},
		Data: data,
	}
}

func newTestEtcdCR(membersAvailable bool, progressing bool) *operatorv1.Etcd {
	conditions := []operatorv1.OperatorCondition{}
	if membersAvailable {
		conditions = append(conditions, operatorv1.OperatorCondition{
			Type:   etcdMembersAvailableCondition,
			Status: operatorv1.ConditionTrue,
			Reason: "EtcdQuorate",
		})
	} else {
		conditions = append(conditions, operatorv1.OperatorCondition{
			Type:   etcdMembersAvailableCondition,
			Status: operatorv1.ConditionFalse,
			Reason: "NoQuorum",
		})
	}
	if progressing {
		conditions = append(conditions, operatorv1.OperatorCondition{
			Type:    etcdMembersProgressingCondition,
			Status:  operatorv1.ConditionTrue,
			Reason:  "MembersNotStarted",
			Message: "1 member has not started",
		})
	} else {
		conditions = append(conditions, operatorv1.OperatorCondition{
			Type:   etcdMembersProgressingCondition,
			Status: operatorv1.ConditionFalse,
			Reason: "AsExpected",
		})
	}
	return &operatorv1.Etcd{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		Status: operatorv1.EtcdStatus{
			StaticPodOperatorStatus: operatorv1.StaticPodOperatorStatus{
				OperatorStatus: operatorv1.OperatorStatus{
					Conditions: conditions,
				},
			},
		},
	}
}

// noopTransitions returns a transitions list that matches SNO->HA on None
// without real listers — validators always pass.
func noopTransitions() []TransitionDescriptor {
	return []TransitionDescriptor{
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
			PreflightValidators: nil,
			UpdateStatus: func(infra *configv1.Infrastructure) {
				infra.Status.ControlPlaneTopology = configv1.HighlyAvailableTopologyMode
				infra.Status.InfrastructureTopology = configv1.HighlyAvailableTopologyMode
			},
			TransitionValidators: nil,
		},
	}
}

// noopTransitionsWithValidators returns the same transitions list as
// noopTransitions, but with the given TransitionValidators wired in so tests
// can control post-transition reconciliation behavior.
func noopTransitionsWithValidators(validators ...TransitionValidatorFunc) []TransitionDescriptor {
	return noopTransitionsWithChecks(namedChecks(validators...)...)
}

// noopTransitionsWithChecks is noopTransitionsWithValidators for tests that
// assert on the names of failing post-transition checks.
func noopTransitionsWithChecks(checks ...PostTransitionCheck) []TransitionDescriptor {
	transitions := noopTransitions()
	transitions[0].TransitionValidators = checks
	return transitions
}

// namedChecks wraps bare validators into post-transition checks named
// Check1, Check2, ... for tests that only care whether checks pass.
func namedChecks(validators ...TransitionValidatorFunc) []PostTransitionCheck {
	var checks []PostTransitionCheck
	for i, validate := range validators {
		checks = append(checks, PostTransitionCheck{Name: fmt.Sprintf("Check%d", i+1), Validate: validate})
	}
	return checks
}

// noopInfraTransitions returns a transitions list that matches
// infrastructure SR->HA without real listers — validators always pass.
func noopInfraTransitions() []TransitionDescriptor {
	return []TransitionDescriptor{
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
			PreflightValidators: nil,
			UpdateStatus: func(infra *configv1.Infrastructure) {
				infra.Status.InfrastructureTopology = configv1.HighlyAvailableTopologyMode
			},
			TransitionValidators: nil,
		},
	}
}

// noopInfraTransitionsWithValidators returns the same transitions list as
// noopInfraTransitions, but with the given TransitionValidators wired in.
func noopInfraTransitionsWithValidators(validators ...TransitionValidatorFunc) []TransitionDescriptor {
	transitions := noopInfraTransitions()
	transitions[0].TransitionValidators = namedChecks(validators...)
	return transitions
}

// reconciliationTestTransitions returns a transitions list whose To spec is a
// wildcard (matches any Infrastructure spec), used to control
// checkClusterReconciliation behavior in tests independent of the infra's
// current spec topology.
func reconciliationTestTransitions(validators ...TransitionValidatorFunc) []TransitionDescriptor {
	return []TransitionDescriptor{
		{
			Name:                 "TestTransition",
			To:                   configv1.InfrastructureSpec{},
			TransitionValidators: namedChecks(validators...),
		},
	}
}

// transitionInProgressConditions returns the standard in-progress operator
// conditions with the transition name recorded in the Reason field.
func transitionInProgressConditions(transitionName string) []operatorv1.OperatorCondition {
	return transitionInProgressConditionsAt(time.Now().Add(-10*time.Minute), transitionName)
}

func transitionInProgressConditionsAt(t time.Time, transitionName string) []operatorv1.OperatorCondition {
	return []operatorv1.OperatorCondition{
		{
			Type:               transitionProgressingCondition,
			Status:             operatorv1.ConditionTrue,
			Reason:             transitionName,
			LastTransitionTime: metav1.NewTime(t),
		},
		{
			Type:               upgradeableCondition,
			Status:             operatorv1.ConditionFalse,
			Reason:             transitionName,
			LastTransitionTime: metav1.NewTime(t),
		},
	}
}

func newTestController(infra *configv1.Infrastructure, conditions []operatorv1.OperatorCondition, preflightChecks []PreflightCheck, transitions []TransitionDescriptor) *TopologyTransitionController {
	return newTestControllerWithClock(infra, conditions, preflightChecks, transitions, clocktesting.NewFakePassiveClock(time.Now()))
}

func newTestControllerWithClock(infra *configv1.Infrastructure, conditions []operatorv1.OperatorCondition, preflightChecks []PreflightCheck, transitions []TransitionDescriptor, clk *clocktesting.FakePassiveClock) *TopologyTransitionController {
	fakeConfigClient := configfakeclient.NewSimpleClientset(infra)

	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	if err := indexer.Add(infra); err != nil {
		panic(fmt.Sprintf("failed to add infra to indexer: %v", err))
	}

	operatorStatus := &operatorv1.OperatorStatus{}
	if len(conditions) > 0 {
		operatorStatus.Conditions = conditions
	}

	return &TopologyTransitionController{
		operatorClient: v1helpers.NewFakeOperatorClient(
			&operatorv1.OperatorSpec{},
			operatorStatus,
			nil,
		),
		infraLister:     configlistersv1.NewInfrastructureLister(indexer),
		infraClient:     fakeConfigClient.ConfigV1().Infrastructures(),
		preflightChecks: preflightChecks,
		transitions:     transitions,
		clock:           clk,
	}
}

// testFixture provides fake listers for building real transition descriptors.
type testFixture struct {
	nodeIndexer          cache.Indexer
	cmIndexer            cache.Indexer
	etcdIndexer          cache.Indexer
	coIndexer            cache.Indexer
	cvIndexer            cache.Indexer
	mcIndexer            cache.Indexer
	mcpIndexer           cache.Indexer
	icIndexer            cache.Indexer
	kasIndexer           cache.Indexer
	oasDeploymentIndexer cache.Indexer

	imageRegistryDeploymentIndexer cache.Indexer
	consoleDeploymentIndexer       cache.Indexer
	monitoringStatefulSetIndexer   cache.Indexer

	nodeLister          corev1listers.NodeLister
	cmLister            corev1listers.ConfigMapNamespaceLister
	etcdLister          operatorv1listers.EtcdLister
	coLister            configlistersv1.ClusterOperatorLister
	cvLister            configlistersv1.ClusterVersionLister
	mcLister            machineconfigv1listers.MachineConfigLister
	mcpLister           machineconfigv1listers.MachineConfigPoolLister
	icLister            operatorv1listers.IngressControllerNamespaceLister
	kasLister           operatorv1listers.KubeAPIServerLister
	oasDeploymentLister appsv1listers.DeploymentNamespaceLister

	imageRegistryDeploymentLister appsv1listers.DeploymentNamespaceLister
	consoleDeploymentLister       appsv1listers.DeploymentNamespaceLister
	monitoringStatefulSetLister   appsv1listers.StatefulSetNamespaceLister

	operatorClient v1helpers.OperatorClient
}

// ingressOperatorNamespace is the namespace IngressControllers live in.
const ingressOperatorNamespace = "openshift-ingress-operator"

const (
	imageRegistryNamespace = "openshift-image-registry"
	consoleNamespace       = "openshift-console"
	monitoringNamespace    = "openshift-monitoring"
)

func newTestFixture() *testFixture {
	nodeIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	cmIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	etcdIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	coIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	cvIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	mcIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	mcpIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	icIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	kasIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	oasDeploymentIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	imageRegistryDeploymentIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	consoleDeploymentIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	monitoringStatefulSetIndexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})

	// Default to no upgrade in progress, so fixtures that don't care about this
	// check don't have to opt in to a passing ClusterVersion.
	if err := cvIndexer.Add(newTestClusterVersion(false)); err != nil {
		panic(fmt.Sprintf("failed to add cluster version to indexer: %v", err))
	}

	return &testFixture{
		nodeIndexer:          nodeIndexer,
		cmIndexer:            cmIndexer,
		etcdIndexer:          etcdIndexer,
		coIndexer:            coIndexer,
		cvIndexer:            cvIndexer,
		mcIndexer:            mcIndexer,
		mcpIndexer:           mcpIndexer,
		icIndexer:            icIndexer,
		kasIndexer:           kasIndexer,
		oasDeploymentIndexer: oasDeploymentIndexer,

		imageRegistryDeploymentIndexer: imageRegistryDeploymentIndexer,
		consoleDeploymentIndexer:       consoleDeploymentIndexer,
		monitoringStatefulSetIndexer:   monitoringStatefulSetIndexer,

		nodeLister:          corev1listers.NewNodeLister(nodeIndexer),
		cmLister:            corev1listers.NewConfigMapLister(cmIndexer).ConfigMaps(etcdNamespace),
		etcdLister:          operatorv1listers.NewEtcdLister(etcdIndexer),
		coLister:            configlistersv1.NewClusterOperatorLister(coIndexer),
		cvLister:            configlistersv1.NewClusterVersionLister(cvIndexer),
		mcLister:            machineconfigv1listers.NewMachineConfigLister(mcIndexer),
		mcpLister:           machineconfigv1listers.NewMachineConfigPoolLister(mcpIndexer),
		icLister:            operatorv1listers.NewIngressControllerLister(icIndexer).IngressControllers(ingressOperatorNamespace),
		kasLister:           operatorv1listers.NewKubeAPIServerLister(kasIndexer),
		oasDeploymentLister: appsv1listers.NewDeploymentLister(oasDeploymentIndexer).Deployments(openShiftAPIServerNamespace),

		imageRegistryDeploymentLister: appsv1listers.NewDeploymentLister(imageRegistryDeploymentIndexer).Deployments(imageRegistryNamespace),
		consoleDeploymentLister:       appsv1listers.NewDeploymentLister(consoleDeploymentIndexer).Deployments(consoleNamespace),
		monitoringStatefulSetLister:   appsv1listers.NewStatefulSetLister(monitoringStatefulSetIndexer).StatefulSets(monitoringNamespace),

		operatorClient: v1helpers.NewFakeOperatorClient(&operatorv1.OperatorSpec{}, &operatorv1.OperatorStatus{}, nil),
	}
}

// withTransitionStartTime sets the transitionProgressingCondition's
// LastTransitionTime, simulating a transition that began at t.
func (f *testFixture) withTransitionStartTime(t time.Time) *testFixture {
	f.operatorClient = v1helpers.NewFakeOperatorClient(&operatorv1.OperatorSpec{}, &operatorv1.OperatorStatus{
		Conditions: []operatorv1.OperatorCondition{
			{
				Type:               transitionProgressingCondition,
				Status:             operatorv1.ConditionTrue,
				LastTransitionTime: metav1.NewTime(t),
			},
		},
	}, nil)
	return f
}

// withClusterVersion replaces the default (not-progressing) ClusterVersion
// with one reflecting the given Progressing state.
func (f *testFixture) withClusterVersion(progressing bool) *testFixture {
	if err := f.cvIndexer.Update(newTestClusterVersion(progressing)); err != nil {
		panic(fmt.Sprintf("failed to update cluster version in indexer: %v", err))
	}
	return f
}

// withDisabledCapability removes a capability from the ClusterVersion's
// enabledCapabilities to simulate a disabled optional component.
func (f *testFixture) withDisabledCapability(cap configv1.ClusterVersionCapability) *testFixture {
	obj, exists, err := f.cvIndexer.GetByKey(clusterVersionName)
	if err != nil || !exists {
		panic("ClusterVersion not found in indexer")
	}
	cv := obj.(*configv1.ClusterVersion).DeepCopy()
	filtered := make([]configv1.ClusterVersionCapability, 0, len(cv.Status.Capabilities.EnabledCapabilities))
	for _, c := range cv.Status.Capabilities.EnabledCapabilities {
		if c != cap {
			filtered = append(filtered, c)
		}
	}
	cv.Status.Capabilities.EnabledCapabilities = filtered
	if err := f.cvIndexer.Update(cv); err != nil {
		panic(fmt.Sprintf("failed to update cluster version in indexer: %v", err))
	}
	return f
}

func (f *testFixture) withNodes(nodes ...*corev1.Node) *testFixture {
	for _, n := range nodes {
		if err := f.nodeIndexer.Add(n); err != nil {
			panic(fmt.Sprintf("failed to add node to indexer: %v", err))
		}
	}
	return f
}

func (f *testFixture) withEtcdEndpoints(memberCount int) *testFixture {
	if err := f.cmIndexer.Add(newTestEtcdEndpointsConfigMap(memberCount)); err != nil {
		panic(fmt.Sprintf("failed to add configmap to indexer: %v", err))
	}
	return f
}

func (f *testFixture) withEtcdCR(membersAvailable bool, progressing bool) *testFixture {
	if err := f.etcdIndexer.Add(newTestEtcdCR(membersAvailable, progressing)); err != nil {
		panic(fmt.Sprintf("failed to add etcd CR to indexer: %v", err))
	}
	return f
}

func (f *testFixture) withClusterOperators(operators ...*configv1.ClusterOperator) *testFixture {
	for _, co := range operators {
		if err := f.coIndexer.Add(co); err != nil {
			panic(fmt.Sprintf("failed to add cluster operator to indexer: %v", err))
		}
	}
	return f
}

func (f *testFixture) withMachineConfigs(configs ...*machineconfigurationv1.MachineConfig) *testFixture {
	for _, mc := range configs {
		if err := f.mcIndexer.Add(mc); err != nil {
			panic(fmt.Sprintf("failed to add MachineConfig to indexer: %v", err))
		}
	}
	return f
}

func (f *testFixture) withMachineConfigPool(pool *machineconfigurationv1.MachineConfigPool) *testFixture {
	if err := f.mcpIndexer.Add(pool); err != nil {
		panic(fmt.Sprintf("failed to add MachineConfigPool to indexer: %v", err))
	}
	return f
}

func (f *testFixture) withIngressController(ic *operatorv1.IngressController) *testFixture {
	if err := f.icIndexer.Add(ic); err != nil {
		panic(fmt.Sprintf("failed to add IngressController to indexer: %v", err))
	}
	return f
}

func (f *testFixture) withKubeAPIServer(kas *operatorv1.KubeAPIServer) *testFixture {
	if err := f.kasIndexer.Add(kas); err != nil {
		panic(fmt.Sprintf("failed to add KubeAPIServer to indexer: %v", err))
	}
	return f
}

func (f *testFixture) withOpenShiftAPIServerDeployment(deployment *appsv1.Deployment) *testFixture {
	if err := f.oasDeploymentIndexer.Add(deployment); err != nil {
		panic(fmt.Sprintf("failed to add OpenShiftAPIServer Deployment to indexer: %v", err))
	}
	return f
}

func (f *testFixture) buildTransitions() []TransitionDescriptor {
	return buildSupportedTransitions(TransitionValidationListers{
		NodeLister:                         f.nodeLister,
		EtcdConfigMapLister:                f.cmLister,
		EtcdLister:                         f.etcdLister,
		KubeAPIServerLister:                f.kasLister,
		OpenShiftAPIServerDeploymentLister: f.oasDeploymentLister,
		IngressControllerLister:            f.icLister,
		MachineConfigLister:                f.mcLister,
		MachineConfigPoolLister:            f.mcpLister,
		OperatorClient:                     f.operatorClient,
		ClusterVersionLister:               f.cvLister,
		ImageRegistryDeploymentLister:      f.imageRegistryDeploymentLister,
		ConsoleDeploymentLister:            f.consoleDeploymentLister,
		MonitoringStatefulSetLister:        f.monitoringStatefulSetLister,
	})
}

func (f *testFixture) buildPreflightChecks() []PreflightCheck {
	return buildGlobalPreflightChecks(f.coLister, f.cvLister)
}

func (f *testFixture) newController(infra *configv1.Infrastructure, conditions []operatorv1.OperatorCondition) *TopologyTransitionController {
	return newTestController(infra, conditions, f.buildPreflightChecks(), f.buildTransitions())
}

func newTestClusterOperator(name string, available, progressing, degraded configv1.ConditionStatus) *configv1.ClusterOperator {
	return &configv1.ClusterOperator{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: configv1.ClusterOperatorStatus{
			Conditions: []configv1.ClusterOperatorStatusCondition{
				{Type: configv1.OperatorAvailable, Status: available},
				{Type: configv1.OperatorProgressing, Status: progressing},
				{Type: configv1.OperatorDegraded, Status: degraded},
			},
		},
	}
}

// defaultEnabledCapabilities lists capabilities enabled by default in test
// fixtures. Tests that validate capability-gating override this via
// withDisabledCapability.
var defaultEnabledCapabilities = []configv1.ClusterVersionCapability{
	configv1.ClusterVersionCapabilityIngress,
	configv1.ClusterVersionCapabilityImageRegistry,
	configv1.ClusterVersionCapabilityConsole,
}

func newTestClusterVersion(progressing bool) *configv1.ClusterVersion {
	status := configv1.ConditionFalse
	if progressing {
		status = configv1.ConditionTrue
	}
	return &configv1.ClusterVersion{
		ObjectMeta: metav1.ObjectMeta{Name: clusterVersionName},
		Status: configv1.ClusterVersionStatus{
			Conditions: []configv1.ClusterOperatorStatusCondition{
				{Type: configv1.OperatorProgressing, Status: status},
			},
			Capabilities: configv1.ClusterVersionCapabilitiesStatus{
				EnabledCapabilities: defaultEnabledCapabilities,
			},
		},
	}
}

func newTestClusterOperatorLister(operators ...*configv1.ClusterOperator) configlistersv1.ClusterOperatorLister {
	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	for _, co := range operators {
		if err := indexer.Add(co); err != nil {
			panic(fmt.Sprintf("failed to add cluster operator to indexer: %v", err))
		}
	}
	return configlistersv1.NewClusterOperatorLister(indexer)
}

func newTestMachineConfig(name string) *machineconfigurationv1.MachineConfig {
	return &machineconfigurationv1.MachineConfig{
		ObjectMeta: metav1.ObjectMeta{Name: name},
	}
}

func newTestMachineConfigAt(name string, created time.Time) *machineconfigurationv1.MachineConfig {
	return &machineconfigurationv1.MachineConfig{
		ObjectMeta: metav1.ObjectMeta{Name: name, CreationTimestamp: metav1.NewTime(created)},
	}
}

func newTestMachineConfigPool(name string, machineCount, readyMachineCount int32) *machineconfigurationv1.MachineConfigPool {
	return &machineconfigurationv1.MachineConfigPool{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: machineconfigurationv1.MachineConfigPoolStatus{
			MachineCount:      machineCount,
			ReadyMachineCount: readyMachineCount,
		},
	}
}

func newTestIngressController(name string, availableReplicas int32) *operatorv1.IngressController {
	return &operatorv1.IngressController{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ingressOperatorNamespace},
		Status: operatorv1.IngressControllerStatus{
			AvailableReplicas: availableReplicas,
		},
	}
}

func newTestKubeAPIServerCR(nodeCount int) *operatorv1.KubeAPIServer {
	nodeStatuses := make([]operatorv1.NodeStatus, nodeCount)
	return &operatorv1.KubeAPIServer{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		Status: operatorv1.KubeAPIServerStatus{
			StaticPodOperatorStatus: operatorv1.StaticPodOperatorStatus{
				NodeStatuses: nodeStatuses,
			},
		},
	}
}

func newTestOpenShiftAPIServerDeployment(readyReplicas int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: openShiftAPIServerDeploymentName, Namespace: openShiftAPIServerNamespace},
		Status: appsv1.DeploymentStatus{
			ReadyReplicas: readyReplicas,
		},
	}
}

func newTestDeployment(name, namespace string, readyReplicas int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Status: appsv1.DeploymentStatus{
			ReadyReplicas: readyReplicas,
		},
	}
}

func newTestStatefulSet(name, namespace string, readyReplicas int32) *appsv1.StatefulSet {
	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Status: appsv1.StatefulSetStatus{
			ReadyReplicas: readyReplicas,
		},
	}
}

func (f *testFixture) withImageRegistryDeployment(readyReplicas int32) *testFixture {
	if err := f.imageRegistryDeploymentIndexer.Add(newTestDeployment("image-registry", imageRegistryNamespace, readyReplicas)); err != nil {
		panic(fmt.Sprintf("failed to add image-registry deployment to indexer: %v", err))
	}
	return f
}

func (f *testFixture) withImageRegistryDeploymentScaled(specReplicas, readyReplicas int32) *testFixture {
	d := newTestDeployment("image-registry", imageRegistryNamespace, readyReplicas)
	d.Spec.Replicas = &specReplicas
	if err := f.imageRegistryDeploymentIndexer.Add(d); err != nil {
		panic(fmt.Sprintf("failed to add image-registry deployment to indexer: %v", err))
	}
	return f
}

func (f *testFixture) withConsoleDeployment(readyReplicas int32) *testFixture {
	if err := f.consoleDeploymentIndexer.Add(newTestDeployment("console", consoleNamespace, readyReplicas)); err != nil {
		panic(fmt.Sprintf("failed to add console deployment to indexer: %v", err))
	}
	return f
}

func (f *testFixture) withMonitoringStatefulSet(name string, readyReplicas int32) *testFixture {
	if err := f.monitoringStatefulSetIndexer.Add(newTestStatefulSet(name, monitoringNamespace, readyReplicas)); err != nil {
		panic(fmt.Sprintf("failed to add %s statefulset to indexer: %v", name, err))
	}
	return f
}

// refreshInfraCache replaces the controller's Infrastructure lister with one
// that serves the live object, as if the informer had caught up.
func refreshInfraCache(t *testing.T, c *TopologyTransitionController) {
	t.Helper()
	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	if err := indexer.Add(currentInfra(t, c)); err != nil {
		t.Fatal(err)
	}
	c.infraLister = configlistersv1.NewInfrastructureLister(indexer)
}

// markTransitionCommitted stamps TopologyTransitionCompleted=False on the
// Infrastructure, representing a transition whose status commit has landed.
// The Reason carries the transition name, mirroring the atomic commit write
// in applyTopologyStatus. The marker carries no timestamp, so soak tests
// fall back to the operator condition anchors; use markTransitionCommittedAt
// to pin the commit time.
func markTransitionCommitted(infra *configv1.Infrastructure, transitionName string) *configv1.Infrastructure {
	return markTransitionCommittedAt(infra, transitionName, time.Time{})
}

// markTransitionCommittedAt is markTransitionCommitted with an explicit
// commit timestamp, mirroring the atomic commit write in applyTopologyStatus.
func markTransitionCommittedAt(infra *configv1.Infrastructure, transitionName string, committedAt time.Time) *configv1.Infrastructure {
	condition := metav1.Condition{
		Type:    configv1.TopologyTransitionCompletedConditionType,
		Status:  metav1.ConditionFalse,
		Reason:  transitionName,
		Message: "Topology transition committed; post-transition reconciliation in progress",
	}
	if !committedAt.IsZero() {
		condition.LastTransitionTime = metav1.NewTime(committedAt)
	}
	infra.Status.TopologyTransitionStatus.Conditions = append(infra.Status.TopologyTransitionStatus.Conditions, condition)
	return infra
}

// applicableTransitions counts the registered descriptors whose source
// matches the Infrastructure's current status: evaluation reports only
// applicable transitions.
func applicableTransitions(transitions []TransitionDescriptor, infra *configv1.Infrastructure) int {
	count := 0
	for i := range transitions {
		if matchesStatus(transitions[i].From, infra.Status) {
			count++
		}
	}
	return count
}

// newTestSNOToHAInfra returns an SNO Infrastructure carrying a complete
// SNO-to-HA request: both spec topology fields set to HighlyAvailable.
func newTestSNOToHAInfra(platformType configv1.PlatformType) *configv1.Infrastructure {
	infra := newTestInfra(
		configv1.HighlyAvailableTopologyMode,
		configv1.SingleReplicaTopologyMode,
		configv1.SingleReplicaTopologyMode,
		platformType,
	)
	infra.Spec.InfrastructureTopology = configv1.HighlyAvailableTopologyMode
	return infra
}

package test

import (
	"os"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	"sigs.k8s.io/yaml"
)

func TestConfigOperatorDeploymentUsesReadOnlyRootFilesystem(t *testing.T) {
	manifest, err := os.ReadFile("../../manifests/0000_10_config-operator_07_deployment.yaml")
	if err != nil {
		t.Fatal(err)
	}

	var deployment appsv1.Deployment
	if err := yaml.Unmarshal(manifest, &deployment); err != nil {
		t.Fatalf("failed to decode deployment: %v", err)
	}

	podSpec := deployment.Spec.Template.Spec
	if len(podSpec.Containers) == 0 {
		t.Fatal("deployment has no containers")
	}
	for _, container := range append(podSpec.InitContainers, podSpec.Containers...) {
		if container.SecurityContext == nil || container.SecurityContext.ReadOnlyRootFilesystem == nil || !*container.SecurityContext.ReadOnlyRootFilesystem {
			t.Errorf("container %q does not have readOnlyRootFilesystem enabled", container.Name)
		}
	}
	assertWritableTmpVolume(t, podSpec, "openshift-config-operator")

	for _, name := range []string{"openshift-api", "openshift-config-operator"} {
		var found bool
		containers := append(podSpec.InitContainers, podSpec.Containers...)
		for _, container := range containers {
			if container.Name == name {
				found = true
				mountFound := false
				for _, mount := range container.VolumeMounts {
					if mount.Name == "available-featuregates" && mount.MountPath == "/available-featuregates" {
						mountFound = true
						break
					}
				}
				if !mountFound {
					t.Errorf("container %q does not mount the feature-gates volume", name)
				}
				break
			}
		}
		if !found {
			t.Errorf("container %q was not found", name)
		}
	}
}

func assertWritableTmpVolume(t *testing.T, podSpec corev1.PodSpec, containerName string) {
	t.Helper()
	for _, volume := range podSpec.Volumes {
		if volume.Name != "tmp" || volume.EmptyDir == nil {
			continue
		}
		for _, container := range podSpec.Containers {
			if container.Name != containerName {
				continue
			}
			for _, mount := range container.VolumeMounts {
				if mount.Name == "tmp" && mount.MountPath == "/tmp" && !mount.ReadOnly {
					return
				}
			}
			t.Fatalf("container %q has no writable /tmp mount", containerName)
		}
		t.Fatalf("container %q was not found", containerName)
	}
	t.Fatal("deployment has no emptyDir volume mounted writable at /tmp")
}

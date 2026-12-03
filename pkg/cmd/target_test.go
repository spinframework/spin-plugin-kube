package cmd

import (
	"bytes"
	"testing"

	spinv1alpha1 "github.com/spinkube/spin-operator/api/v1alpha1"
	"github.com/spinkube/spin-plugin-kube/pkg/kube"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestTargetCommand(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, spinv1alpha1.AddToScheme(scheme))
	runtimeClass := "wasmtime-spin-v2"
	executor := &spinv1alpha1.SpinAppExecutor{
		ObjectMeta: metav1.ObjectMeta{Name: "custom", Namespace: "apps"},
		Spec: spinv1alpha1.SpinAppExecutorSpec{
			CreateDeployment: true,
			DeploymentConfig: &spinv1alpha1.ExecutorDeploymentConfig{RuntimeClassName: &runtimeClass},
		},
	}
	shim := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "runtime.spinkube.dev/v1alpha1",
		"kind":       "Shim",
		"metadata":   map[string]interface{}{"name": "spin-v2"},
		"spec": map[string]interface{}{
			"runtimeClass": map[string]interface{}{"name": runtimeClass},
			"fetchStrategy": map[string]interface{}{"platforms": []interface{}{
				map[string]interface{}{"location": "https://github.com/spinframework/containerd-shim-spin/releases/download/v0.28.0/containerd-shim-spin-v2-linux-x86_64.tar.gz"},
			}},
		},
	}}
	oldImpl, oldNamespace, oldExecutor := kubeImpl, namespace, targetExecutor
	t.Cleanup(func() {
		kubeImpl, namespace, targetExecutor = oldImpl, oldNamespace, oldExecutor
		targetCmd.SetOut(nil)
	})
	kubeImpl = kube.New(fake.NewClientBuilder().WithScheme(scheme).WithObjects(executor, shim).Build(), nil)
	namespace, targetExecutor = "apps", "custom"
	var output bytes.Buffer
	targetCmd.SetOut(&output)

	require.NoError(t, targetCmd.RunE(targetCmd, nil))
	require.Contains(t, output.String(), `targets = ["containerd-shim-spin@0.28.0"]`)
	require.Contains(t, output.String(), "If targets already exists")
	require.Contains(t, output.String(), "Run spin build")
	require.Contains(t, targetCmd.Long, "only supports executors that target the containerd-shim-spin runtime")
}

package cmd

import (
	"bytes"
	"os"
	"path/filepath"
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
	oldImpl, oldNamespace, oldExecutor, oldWrite := kubeImpl, namespace, targetExecutor, targetWrite
	t.Cleanup(func() {
		kubeImpl, namespace, targetExecutor, targetWrite = oldImpl, oldNamespace, oldExecutor, oldWrite
		targetCmd.SetOut(nil)
	})
	kubeImpl = kube.New(fake.NewClientBuilder().WithScheme(scheme).WithObjects(executor, shim).Build(), nil)
	namespace, targetExecutor = "apps", "custom"
	var output bytes.Buffer
	targetCmd.SetOut(&output)

	require.NoError(t, targetCmd.RunE(targetCmd, nil))
	require.Contains(t, output.String(), `targets = ["containerd-shim-spin@0.28.0"]`)
	require.Contains(t, output.String(), "If targets already exists")
	require.Contains(t, output.String(), "spin build")
	require.Contains(t, targetCmd.Long, "only supports executors that target the containerd-shim-spin runtime")

	dir := t.TempDir()
	t.Chdir(dir)
	targetWrite = true
	manifest := "spin_manifest_version = 2\n[application]\nname = 'hello'\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "spin.toml"), []byte(manifest), 0o600))
	output.Reset()
	require.NoError(t, targetCmd.RunE(targetCmd, nil))
	require.Contains(t, output.String(), "Added containerd-shim-spin@0.28.0")
	content, err := os.ReadFile(filepath.Join(dir, "spin.toml"))
	require.NoError(t, err)
	require.Contains(t, string(content), `targets = ["containerd-shim-spin@0.28.0"]`)
	output.Reset()
	require.NoError(t, targetCmd.RunE(targetCmd, nil))
	require.Contains(t, output.String(), "Already present:")
	require.NoError(t, os.Remove(filepath.Join(dir, "spin.toml")))
	require.ErrorContains(t, targetCmd.RunE(targetCmd, nil), "read Spin manifest")
}

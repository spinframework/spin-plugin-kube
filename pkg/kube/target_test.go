package kube

import (
	"context"
	"errors"
	"fmt"
	"testing"

	spinv1alpha1 "github.com/spinkube/spin-operator/api/v1alpha1"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func releaseURL(v, arch string) string {
	return fmt.Sprintf("https://github.com/spinframework/containerd-shim-spin/releases/download/v%s/containerd-shim-spin-v2-linux-%s.tar.gz", v, arch)
}

func testShim(name, runtimeClass string, locations ...string) *unstructured.Unstructured {
	platforms := make([]interface{}, 0, len(locations))
	for _, location := range locations {
		platforms = append(platforms, map[string]interface{}{"location": location})
	}
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "runtime.spinkube.dev/v1alpha1",
		"kind":       "Shim",
		"metadata":   map[string]interface{}{"name": name},
		"spec": map[string]interface{}{
			"runtimeClass":  map[string]interface{}{"name": runtimeClass},
			"fetchStrategy": map[string]interface{}{"platforms": platforms},
		},
	}}
}

func testExecutor(namespace, name, runtimeClass string) *spinv1alpha1.SpinAppExecutor {
	return &spinv1alpha1.SpinAppExecutor{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Spec: spinv1alpha1.SpinAppExecutorSpec{
			CreateDeployment: true,
			DeploymentConfig: &spinv1alpha1.ExecutorDeploymentConfig{RuntimeClassName: &runtimeClass},
		},
	}
}

func testImpl(t *testing.T, objects ...client.Object) *Impl {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, spinv1alpha1.AddToScheme(scheme))
	return New(fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build(), nil)
}

func TestDiscoverShimTarget(t *testing.T) {
	executor := testExecutor("apps", "custom", "wasmtime-spin-v2")
	shim := testShim("spin-v2", "wasmtime-spin-v2", releaseURL("0.28.0", "aarch64"), releaseURL("0.28.0", "x86_64"))
	other := testShim("other", "other-class", releaseURL("0.29.0", "x86_64"))
	impl := testImpl(t, executor, shim, other)

	target, err := impl.DiscoverShimTarget(context.Background(), "apps", "custom")
	require.NoError(t, err)
	require.Equal(t, ShimTarget{Version: "0.28.0", Shim: "spin-v2", RuntimeClass: "wasmtime-spin-v2"}, target)

	_, err = impl.DiscoverShimTarget(context.Background(), "other-namespace", "custom")
	require.ErrorContains(t, err, "get SpinAppExecutor other-namespace/custom")
}

func TestDiscoverShimTargetFailures(t *testing.T) {
	tests := []struct {
		name     string
		executor *spinv1alpha1.SpinAppExecutor
		shims    []*unstructured.Unstructured
		want     string
	}{
		{"external executor", func() *spinv1alpha1.SpinAppExecutor {
			e := testExecutor("apps", "custom", "wasmtime-spin-v2")
			e.Spec.CreateDeployment = false
			return e
		}(), nil, "does not configure a shim runtime class"},
		{"image executor", func() *spinv1alpha1.SpinAppExecutor {
			e := testExecutor("apps", "custom", "wasmtime-spin-v2")
			e.Spec.DeploymentConfig.SpinImage = ptr("spin:latest")
			return e
		}(), nil, "does not configure a shim runtime class"},
		{"no matching shim", testExecutor("apps", "custom", "missing"), nil, "found 0"},
		{"ambiguous shim", testExecutor("apps", "custom", "wasmtime-spin-v2"), []*unstructured.Unstructured{
			testShim("one", "wasmtime-spin-v2", releaseURL("0.28.0", "aarch64")),
			testShim("two", "wasmtime-spin-v2", releaseURL("0.28.0", "x86_64")),
		}, "found 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			objects := []client.Object{tt.executor}
			for _, shim := range tt.shims {
				objects = append(objects, shim)
			}
			_, err := testImpl(t, objects...).DiscoverShimTarget(context.Background(), "apps", "custom")
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestShimReleaseVersion(t *testing.T) {
	tests := []struct {
		name      string
		locations []string
		want      string
		err       string
	}{
		{"matching platforms", []string{releaseURL("0.28.0", "aarch64"), releaseURL("0.28.0", "x86_64")}, "0.28.0", ""},
		{"different versions", []string{releaseURL("0.28.0", "aarch64"), releaseURL("0.29.0", "x86_64")}, "", "different shim versions"},
		{"mirror", []string{"https://example.com/shim.tar.gz"}, "", "unrecognized"},
		{"unrecognized platform among official URLs", []string{releaseURL("0.28.0", "aarch64"), "https://example.com/shim.tar.gz"}, "", "unrecognized"},
		{"invalid version", []string{releaseURL("0.028.0", "aarch64")}, "", "invalid shim release version"},
		{"invalid version characters", []string{releaseURL("0.28.0 ", "aarch64")}, "", "unrecognized"},
		{"old version", []string{releaseURL("0.27.0", "aarch64")}, "", "predates"},
		{"prerelease before first definition", []string{releaseURL("0.28.0-rc.1", "aarch64")}, "", "predates"},
		{"no locations", nil, "", "no supported fetch location"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := shimReleaseVersion(testShim("spin", "runtime", tt.locations...))
			if tt.err != "" {
				require.ErrorContains(t, err, tt.err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.want, got)
			}
		})
	}
}

func TestShimReleaseVersionAnonHTTP(t *testing.T) {
	shim := testShim("spin", "runtime")
	require.NoError(t, unstructured.SetNestedField(shim.Object, releaseURL("0.28.0", "x86_64"), "spec", "fetchStrategy", "anonHttp", "location"))
	got, err := shimReleaseVersion(shim)
	require.NoError(t, err)
	require.Equal(t, "0.28.0", got)

	require.NoError(t, unstructured.SetNestedSlice(shim.Object, []interface{}{map[string]interface{}{"location": "https://example.com/custom"}}, "spec", "fetchStrategy", "platforms"))
	_, err = shimReleaseVersion(shim)
	require.ErrorContains(t, err, "unrecognized")
}

type failingListClient struct{ client.Client }

func (c failingListClient) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return errors.New("list forbidden")
}

func TestDiscoverShimTargetListError(t *testing.T) {
	impl := testImpl(t, testExecutor("apps", "custom", "runtime"))
	impl.kubeclient = failingListClient{impl.kubeclient}
	_, err := impl.DiscoverShimTarget(context.Background(), "apps", "custom")
	require.ErrorContains(t, err, "list Runtime Class Manager Shims: list forbidden")
}

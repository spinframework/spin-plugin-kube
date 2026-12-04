package kube

import (
	"context"
	"fmt"
	"regexp"

	spinv1alpha1 "github.com/spinkube/spin-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/version"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var shimReleaseURL = regexp.MustCompile(`^https://github\.com/spinframework/containerd-shim-spin/releases/download/v([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)/containerd-shim-spin-v2-linux-(aarch64|x86_64|arm64|amd64)\.tar\.gz$`)

// ShimTarget describes the desired shim version, not the state of individual nodes.
type ShimTarget struct {
	Version      string
	Shim         string
	RuntimeClass string
}

func (i *Impl) DiscoverShimTarget(ctx context.Context, namespace, executorName string) (ShimTarget, error) {
	var executor spinv1alpha1.SpinAppExecutor
	if err := i.kubeclient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: executorName}, &executor); err != nil {
		return ShimTarget{}, fmt.Errorf("get SpinAppExecutor %s/%s: %w", namespace, executorName, err)
	}
	config := executor.Spec.DeploymentConfig
	if !executor.Spec.CreateDeployment || config == nil || config.RuntimeClassName == nil || *config.RuntimeClassName == "" || config.SpinImage != nil && *config.SpinImage != "" {
		return ShimTarget{}, fmt.Errorf("SpinAppExecutor %s/%s does not configure a shim runtime class", namespace, executorName)
	}
	runtimeClass := *config.RuntimeClassName

	shims := &unstructured.UnstructuredList{}
	shims.SetGroupVersionKind(schema.GroupVersionKind{Group: "runtime.spinkube.dev", Version: "v1alpha1", Kind: "ShimList"})
	if err := i.kubeclient.List(ctx, shims); err != nil {
		return ShimTarget{}, fmt.Errorf("list Runtime Class Manager Shims: %w", err)
	}

	var matches []unstructured.Unstructured
	for _, shim := range shims.Items {
		name, found, err := unstructured.NestedString(shim.Object, "spec", "runtimeClass", "name")
		if err != nil {
			return ShimTarget{}, fmt.Errorf("read runtime class of Shim %s: %w", shim.GetName(), err)
		}
		if found && name == runtimeClass {
			matches = append(matches, shim)
		}
	}
	if len(matches) != 1 {
		return ShimTarget{}, fmt.Errorf("expected one Runtime Class Manager Shim for runtime class %q, found %d", runtimeClass, len(matches))
	}

	shim := matches[0]
	shimVersion, err := shimReleaseVersion(&shim)
	if err != nil {
		return ShimTarget{}, fmt.Errorf("cannot determine target from Shim %s: %w", shim.GetName(), err)
	}
	return ShimTarget{Version: shimVersion, Shim: shim.GetName(), RuntimeClass: runtimeClass}, nil
}

func shimReleaseVersion(shim *unstructured.Unstructured) (string, error) {
	platforms, _, err := unstructured.NestedSlice(shim.Object, "spec", "fetchStrategy", "platforms")
	if err != nil {
		return "", fmt.Errorf("read platform fetch sources: %w", err)
	}

	var locations []string
	if len(platforms) > 0 {
		for _, platform := range platforms {
			entry, ok := platform.(map[string]interface{})
			if !ok {
				return "", fmt.Errorf("invalid platform fetch source")
			}
			location, found, err := unstructured.NestedString(entry, "location")
			if err != nil || !found || location == "" {
				return "", fmt.Errorf("invalid or missing platform location")
			}
			locations = append(locations, location)
		}
	} else {
		location, found, err := unstructured.NestedString(shim.Object, "spec", "fetchStrategy", "anonHttp", "location")
		if err != nil || !found || location == "" {
			return "", fmt.Errorf("no supported fetch location")
		}
		locations = append(locations, location)
	}

	var result string
	for _, location := range locations {
		match := shimReleaseURL.FindStringSubmatch(location)
		if match == nil {
			return "", fmt.Errorf("unrecognized containerd-shim-spin release URL %q", location)
		}
		parsed, err := version.ParseSemantic(match[1])
		if err != nil {
			return "", fmt.Errorf("invalid shim release version %q: %w", match[1], err)
		}
		if parsed.LessThan(version.MustParseSemantic("0.27.2")) {
			return "", fmt.Errorf("shim release %s predates published target definitions (starting at 0.27.2)", match[1])
		}
		if result != "" && result != match[1] {
			return "", fmt.Errorf("platform fetch sources use different shim versions")
		}
		result = match[1]
	}
	return result, nil
}

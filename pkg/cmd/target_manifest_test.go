package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"
)

func TestInsertManifestTarget(t *testing.T) {
	const target = "containerd-shim-spin@0.28.0"
	tests := []struct {
		name     string
		input    string
		expected string
		changed  bool
	}{
		{
			"application table and comments",
			"spin_manifest_version = 2\n[application] # app\nname = \"hello\"\n[component.hello]\nsource = \"hello.wasm\"\n",
			"spin_manifest_version = 2\n[application] # app\ntargets = [\"containerd-shim-spin@0.28.0\"]\nname = \"hello\"\n[component.hello]\nsource = \"hello.wasm\"\n",
			true,
		},
		{
			"multiline targets with comments",
			"spin_manifest_version = 2\n[application]\nname = 'hello'\ntargets = [\n  # existing\n  'spin-up@3.4',\n  { path = 'local.toml' },\n]\n",
			"spin_manifest_version = 2\n[application]\nname = 'hello'\ntargets = [\"containerd-shim-spin@0.28.0\",\n  # existing\n  'spin-up@3.4',\n  { path = 'local.toml' },\n]\n",
			true,
		},
		{
			"empty array with comment",
			"spin_manifest_version = 2\n[application]\nname = 'hello'\ntargets = [ # comment\n]\n",
			"spin_manifest_version = 2\n[application]\nname = 'hello'\ntargets = [\"containerd-shim-spin@0.28.0\" # comment\n]\n",
			true,
		},
		{
			"existing target is idempotent",
			"spin_manifest_version = 2\n[application]\nname = 'hello'\ntargets = ['containerd-shim-spin@0.28.0']\n",
			"spin_manifest_version = 2\n[application]\nname = 'hello'\ntargets = ['containerd-shim-spin@0.28.0']\n",
			false,
		},
		{
			"inline application",
			"spin_manifest_version = 2\napplication = { name = 'hello' }\n",
			"spin_manifest_version = 2\napplication = {targets = [\"containerd-shim-spin@0.28.0\"],  name = 'hello' }\n",
			true,
		},
		{
			"inline application targets",
			"spin_manifest_version = 2\napplication = { name = 'hello', targets = ['other'] }\n",
			"spin_manifest_version = 2\napplication = { name = 'hello', targets = [\"containerd-shim-spin@0.28.0\", 'other'] }\n",
			true,
		},
		{
			"existing dotted targets",
			"spin_manifest_version = 2\napplication.name = 'hello'\napplication.targets = ['other']\n",
			"spin_manifest_version = 2\napplication.name = 'hello'\napplication.targets = [\"containerd-shim-spin@0.28.0\", 'other']\n",
			true,
		},
		{
			"dotted keys",
			"spin_manifest_version = 2\napplication.name = 'hello'\n[component.hello]\nsource = 'hello.wasm'\n",
			"application.targets = [\"containerd-shim-spin@0.28.0\"]\nspin_manifest_version = 2\napplication.name = 'hello'\n[component.hello]\nsource = 'hello.wasm'\n",
			true,
		},
		{
			"windows newlines",
			"spin_manifest_version = 2\r\n[application]\r\nname = 'hello'\r\n",
			"spin_manifest_version = 2\r\n[application]\r\ntargets = [\"containerd-shim-spin@0.28.0\"]\r\nname = 'hello'\r\n",
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed, err := insertManifestTarget([]byte(tt.input), target)
			require.NoError(t, err)
			require.Equal(t, tt.changed, changed)
			require.Equal(t, tt.expected, string(got))
			var parsed map[string]any
			require.NoError(t, toml.Unmarshal(got, &parsed))
			_, changed, err = insertManifestTarget(got, target)
			require.NoError(t, err)
			require.False(t, changed)
		})
	}
}

func TestAddManifestTargetErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spin.toml")
	_, err := addManifestTarget(path, "containerd-shim-spin@0.28.0")
	require.ErrorContains(t, err, "read Spin manifest")

	for _, input := range []string{
		"not toml",
		"spin_manifest_version = 1\nname = 'old'\n",
		"spin_manifest_version = 2\n[application]\nname = 'hello'\ntargets = 'other'\n",
	} {
		require.NoError(t, os.WriteFile(path, []byte(input), 0o640))
		_, err = addManifestTarget(path, "containerd-shim-spin@0.28.0")
		require.Error(t, err)
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, input, string(got))
	}
}

func TestAddManifestTargetPreservesPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spin.toml")
	require.NoError(t, os.WriteFile(path, []byte("spin_manifest_version = 2\n[application]\nname = 'hello'\n"), 0o640))
	changed, err := addManifestTarget(path, "containerd-shim-spin@0.28.0")
	require.NoError(t, err)
	require.True(t, changed)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
}

func TestAddManifestTargetThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.toml")
	link := filepath.Join(dir, "spin.toml")
	require.NoError(t, os.WriteFile(path, []byte("spin_manifest_version = 2\n[application]\nname = 'hello'\n"), 0o600))
	require.NoError(t, os.Symlink("app.toml", link))
	changed, err := addManifestTarget(link, "containerd-shim-spin@0.28.0")
	require.NoError(t, err)
	require.True(t, changed)
	info, err := os.Lstat(link)
	require.NoError(t, err)
	require.NotZero(t, info.Mode()&os.ModeSymlink)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(content), `targets = ["containerd-shim-spin@0.28.0"]`)
}

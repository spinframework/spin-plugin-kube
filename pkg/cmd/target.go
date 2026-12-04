package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var (
	targetExecutor string
	targetWrite    bool
)

var targetCmd = &cobra.Command{
	Use:   "target",
	Short: "Recommend a target for a containerd-shim-spin executor",
	Long: `Recommend a Spin manifest target based on a Runtime Class Manager Shim.

This command only supports executors that target the containerd-shim-spin runtime.
It infers the desired shim version from official release URLs; it does not verify
the version installed on nodes or whether the target definition exists.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		target, err := kubeImpl.DiscoverShimTarget(cmd.Context(), namespace, targetExecutor)
		if err != nil {
			return err
		}

		if targetWrite {
			changed, err := addManifestTarget("spin.toml", "containerd-shim-spin@"+target.Version)
			if err != nil {
				return err
			}
			action := "Added"
			if !changed {
				action = "Already present:"
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s containerd-shim-spin@%s in spin.toml.\nRun 'spin build' to check compatibility. The Shim specification does not verify installed nodes or target availability.\n", action, target.Version)
			return err
		}

		_, err = fmt.Fprintf(cmd.OutOrStdout(), `Shim %s specifies containerd-shim-spin v%s for runtime class %s.

Add the following to the [application] section of spin.toml:
  targets = ["containerd-shim-spin@%s"]

If targets already exists, add this target to the existing array instead.
Run 'spin build' to check compatibility. This recommendation is based on the
Shim specification; it does not verify installed nodes or target availability.
`, target.Shim, target.Version, target.RuntimeClass, target.Version)
		return err
	},
}

func init() {
	targetCmd.Flags().StringVar(&targetExecutor, "executor", defaultSpinAppExecutor, "The SpinAppExecutor used to run the application")
	targetCmd.Flags().BoolVar(&targetWrite, "write", false, "Add the recommended target to spin.toml in the current directory")
	configFlags.AddFlags(targetCmd.Flags())
	rootCmd.AddCommand(targetCmd)
}

// Command aios-vault is a cross-platform multicall CLI wrapper and session
// manager for per-agent Infisical Agent Vault identities.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/astrateam-net/aios-vault/config"
	"github.com/astrateam-net/aios-vault/installer"
	"github.com/astrateam-net/aios-vault/launcher"
	"github.com/astrateam-net/aios-vault/store"
	"github.com/astrateam-net/aios-vault/vault"
)

var version = "dev"

func main() {
	ctx := context.Background()

	// Multicall fast-path: when invoked through a symlink or shim named after
	// an agent or `gh`, bypass Cobra and never write anything to stdout.
	if invoked := invokedName(os.Args[0]); invoked != "aios-vault" {
		if err := dispatchMulticall(ctx, invoked, os.Args[1:]); err != nil {
			exitWithError(err)
		}
		return
	}

	if err := newRootCmd().ExecuteContext(ctx); err != nil {
		exitWithError(err)
	}
}

func invokedName(arg0 string) string {
	base := filepath.Base(arg0)
	return strings.TrimSuffix(strings.ToLower(base), ".exe")
}

func dispatchMulticall(ctx context.Context, name string, args []string) error {
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	tokens, err := store.New(cfg)
	if err != nil {
		return err
	}
	l := launcher.New(cfg, tokens)
	if name == "gh" {
		return l.LaunchGH(ctx, args)
	}
	return l.LaunchAgent(ctx, name, args)
}

func exitWithError(err error) {
	var codeErr *launcher.ExitCodeError
	if errors.As(err, &codeErr) {
		os.Exit(codeErr.Code)
	}
	fmt.Fprintf(os.Stderr, "aios-vault: %v\n", err)
	os.Exit(1)
}

func newRootCmd() *cobra.Command {
	var configPath string

	root := &cobra.Command{
		Use:           "aios-vault",
		Short:         "Per-agent Infisical Agent Vault wrapper and identity manager",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVarP(&configPath, "config", "c", "", "path to config YAML (default: $AIOS_VAULT_CONFIG or XDG config)")

	root.AddCommand(
		newApplyCmd(&configPath),
		newUninstallCmd(&configPath),
		newSyncCmd(&configPath),
		newRevokeCmd(&configPath),
		newStatusCmd(&configPath),
		newRunCmd(&configPath),
		newVersionCmd(),
	)
	return root
}

func newApplyCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "apply",
		Short: "Generate per-agent identities and install multicall wrappers",
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := config.Load(*configPath)
			if err != nil {
				return err
			}
			res, err := installer.Install(cfg, "")
			if err != nil {
				return err
			}
			names := make([]string, 0, len(res.AgentWrappers))
			for name := range res.AgentWrappers {
				names = append(names, name)
			}
			slices.Sort(names)
			for _, name := range names {
				fmt.Printf("installed wrapper %s -> %s\n", name, res.AgentWrappers[name])
			}
			if res.GHWrapper != "" {
				fmt.Printf("installed gh wrapper -> %s\n", res.GHWrapper)
			}
			return nil
		},
	}
}

func newUninstallCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Remove installed multicall wrappers",
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := config.Load(*configPath)
			if err != nil {
				return err
			}
			if err := installer.Uninstall(cfg); err != nil {
				return err
			}
			fmt.Println("removed wrappers")
			return nil
		},
	}
}

func newSyncCmd(configPath *string) *cobra.Command {
	var agents []string
	var applyAfter bool

	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Mint/refresh per-agent Infisical Agent Vault sessions and signing keys",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(*configPath)
			if err != nil {
				return err
			}
			tokens, err := store.New(cfg)
			if err != nil {
				return err
			}
			creds, err := vault.ResolveCredentials(cmd.Context(), cfg)
			if err != nil {
				return err
			}
			backend, err := vault.NewInfisicalBackend(cmd.Context(), cfg.InfisicalDomain, creds)
			if err != nil {
				return err
			}
			results, err := vault.Sync(cmd.Context(), cfg, tokens, backend, agents)
			if err != nil {
				return err
			}
			for _, r := range results {
				exp := "never"
				if r.ExpiresAt != nil {
					exp = r.ExpiresAt.Format("2006-01-02T15:04:05Z07:00")
				}
				fmt.Printf("synced %s: session=%s expires=%s", r.Agent, r.SessionID, exp)
				if r.SigningKey != "" {
					fmt.Printf(" signing_key=%s", r.SigningKey)
				}
				fmt.Println()
			}
			if applyAfter {
				if _, err := installer.Install(cfg, ""); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&agents, "agent", nil, "limit sync to specific agent name(s)")
	cmd.Flags().BoolVar(&applyAfter, "apply", true, "regenerate identities and wrappers after sync")
	return cmd
}

func newRevokeCmd(configPath *string) *cobra.Command {
	var agents []string

	cmd := &cobra.Command{
		Use:   "revoke",
		Short: "Revoke recorded Infisical Agent Vault sessions and remove local tokens",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(*configPath)
			if err != nil {
				return err
			}
			tokens, err := store.New(cfg)
			if err != nil {
				return err
			}
			creds, err := vault.ResolveCredentials(cmd.Context(), cfg)
			if err != nil {
				return err
			}
			backend, err := vault.NewInfisicalBackend(cmd.Context(), cfg.InfisicalDomain, creds)
			if err != nil {
				return err
			}
			revoked, err := vault.Revoke(cmd.Context(), cfg, tokens, backend, agents)
			if err != nil {
				return err
			}
			for _, name := range revoked {
				fmt.Printf("revoked %s\n", name)
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&agents, "agent", nil, "limit revoke to specific agent name(s)")
	return cmd
}

func newStatusCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show configured agents, wrappers, tokens, and session metadata",
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := config.Load(*configPath)
			if err != nil {
				return err
			}
			tokens, err := store.New(cfg)
			if err != nil {
				return err
			}
			records, err := vault.LoadMetadata(cfg.SessionsMetadataPath())
			if err != nil {
				return err
			}

			names := make([]string, 0, len(cfg.Agents))
			for name := range cfg.Agents {
				names = append(names, name)
			}
			slices.Sort(names)

			tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "AGENT\tBUNDLE\tON_BEHALF_OF\tTOKEN\tSESSION_ID\tEXPIRES\tSIGNING_KEY")
			for _, name := range names {
				a := cfg.Agents[name]
				tokState := "missing"
				if _, err := tokens.Get(name); err == nil {
					tokState = "ok"
				}
				sessID := "-"
				expires := "-"
				if rec, ok := records[name]; ok {
					sessID = rec.ID
					if rec.ExpiresAt != nil {
						expires = rec.ExpiresAt.Format("2006-01-02T15:04Z")
					} else {
						expires = "never"
					}
				}
				keyState := "-"
				if kp := cfg.EffectiveSigningKeyFile(name); kp != "" {
					if _, err := os.Stat(kp); err == nil {
						keyState = "ok"
					} else {
						keyState = "missing"
					}
				}
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					name, a.Bundle, a.OnBehalfOf, tokState, sessID, expires, keyState)
			}
			return tw.Flush()
		},
	}
}

func newRunCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:                "run <agent> [-- args...]",
		Short:              "Explicitly launch an agent through its Agent Vault wrapper",
		Args:               cobra.MinimumNArgs(1),
		DisableFlagParsing: false,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(*configPath)
			if err != nil {
				return err
			}
			tokens, err := store.New(cfg)
			if err != nil {
				return err
			}
			return launcher.New(cfg, tokens).LaunchAgent(cmd.Context(), args[0], args[1:])
		},
	}
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print aios-vault version",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Println(version)
		},
	}
}

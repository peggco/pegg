package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/manifoldco/promptui"
	"github.com/spf13/cobra"

	"github.com/peggco/pegg/internal/core/config"
)

func (c *CLI) newLogoutCommand() *cobra.Command {
	var provider string
	cmd := &cobra.Command{
		Use:   "logout [provider]",
		Short: "Log out of a provider and remove its saved API key",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(provider)
			if len(args) > 0 {
				if name != "" {
					return fmt.Errorf("cli: specify the provider as an argument or with --provider, not both")
				}
				name = strings.TrimSpace(args[0])
			}
			return c.runLogout(cmd.OutOrStdout(), name, selectLoggedInProvider)
		},
	}
	cmd.Flags().StringVar(&provider, "provider", "", "provider to log out from (lists logged-in providers when omitted)")
	return cmd
}

func (c *CLI) runLogout(out io.Writer, provider string, selectProvider func([]config.LLMConfig) (string, error)) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("cli: load config: %w", err)
	}

	if provider == "" {
		loggedIn := loggedInProviders(cfg)
		if len(loggedIn) == 0 {
			fmt.Fprintln(out, "No logged-in providers")
			return nil
		}
		if selectProvider == nil {
			selectProvider = selectLoggedInProvider
		}
		selected, err := selectProvider(loggedIn)
		if err != nil {
			return err
		}
		provider = strings.TrimSpace(selected)
	}
	if provider == "" {
		return fmt.Errorf("cli: provider name is required")
	}

	found := false
	loggedIn := false
	for _, p := range cfg.Providers {
		if p.Provider != provider {
			continue
		}
		found = true
		if strings.TrimSpace(p.APIKey) != "" {
			loggedIn = true
		}
		break
	}
	if !found {
		return fmt.Errorf("cli: provider %q is not configured", provider)
	}
	if !loggedIn {
		return fmt.Errorf("cli: provider %q is not logged in", provider)
	}

	if err := config.Update(func(cfg *config.Config) error {
		clearProviderAPIKey(cfg, provider)
		return nil
	}); err != nil {
		return fmt.Errorf("cli: clear provider credentials: %w", err)
	}
	fmt.Fprintf(out, "Logged out of %s\n", provider)
	return nil
}

func loggedInProviders(cfg *config.Config) []config.LLMConfig {
	if cfg == nil {
		return nil
	}
	out := make([]config.LLMConfig, 0, len(cfg.Providers))
	for _, p := range cfg.Providers {
		if strings.TrimSpace(p.Provider) == "" || strings.TrimSpace(p.APIKey) == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

func selectLoggedInProvider(providers []config.LLMConfig) (string, error) {
	items := make([]string, 0, len(providers))
	for _, p := range providers {
		items = append(items, p.Provider)
	}
	p := promptui.Select{
		Label: "Select a provider to log out",
		Items: items,
		Size:  10,
	}
	_, result, err := p.Run()
	if err != nil {
		return "", fmt.Errorf("cli: select provider: %w", err)
	}
	return result, nil
}

func clearProviderAPIKey(cfg *config.Config, provider string) {
	for i := range cfg.Providers {
		if cfg.Providers[i].Provider == provider {
			cfg.Providers[i].APIKey = ""
		}
	}
	if cfg.STT == nil {
		return
	}
	for i := range cfg.STT.Providers {
		if cfg.STT.Providers[i].Provider == provider {
			cfg.STT.Providers[i].APIKey = ""
		}
	}
	if cfg.STT.Provider == provider {
		cfg.STT.APIKey = ""
	}
}

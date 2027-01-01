package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/manifoldco/promptui"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/pegglogin"
)

var (
	foreverLogin    = pegglogin.Login
	foreverVerify   = pegglogin.Verify
	foreverDefaults = pegglogin.FetchDefaults
)

type loginOptions struct {
	provider      string
	apiKey        string
	noBrowser     bool
	port          int
	device        string
	applyDefaults bool
	noDefaults    bool
	defaultsURL   string
}

func (c *CLI) newLoginCommand() *cobra.Command {
	opts := &loginOptions{}
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Add or update a provider (or log in to Pegg Forever)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.runLogin(cmd, opts, c.selectProvider, c.promptAPIKey)
		},
	}

	cmd.Flags().StringVar(&opts.provider, "provider", "", "provider name to log in to")
	cmd.Flags().StringVar(&opts.apiKey, "api-key", "", "provider API key (for pegg-forever, skips the browser login)")
	cmd.Flags().BoolVar(&opts.noBrowser, "no-browser", false, "print the Pegg Forever approval URL instead of opening a browser")
	cmd.Flags().IntVar(&opts.port, "port", 0, "Pegg Forever local callback port (0 chooses a free port)")
	cmd.Flags().StringVar(&opts.device, "device", "", "device name shown on the website for Pegg Forever browser login")
	cmd.Flags().BoolVar(&opts.applyDefaults, "defaults", false, "apply recommended defaults without asking")
	cmd.Flags().BoolVar(&opts.noDefaults, "no-defaults", false, "skip recommended defaults")
	cmd.Flags().StringVar(&opts.defaultsURL, "defaults-url", "", "override the recommended defaults endpoint")
	cmd.MarkFlagsMutuallyExclusive("defaults", "no-defaults")

	return cmd
}

func (c *CLI) runLogin(cmd *cobra.Command, opts *loginOptions, selectProvider func() (string, error), promptAPIKey func() (string, error)) error {
	if opts == nil {
		opts = &loginOptions{}
	}
	provider := opts.provider
	if provider == "" {
		p, err := selectProvider()
		if err != nil {
			return err
		}
		provider = p
	} else if !llm.HasProvider(provider) {
		return fmt.Errorf("cli: unknown provider %q (available: %v)", provider, llm.ListProviders())
	}

	if provider == pegglogin.ProviderName {
		out := io.Writer(io.Discard)
		if cmd != nil {
			if w := cmd.OutOrStdout(); w != nil {
				out = w
			}
		}
		return c.loginPeggForever(cmd, out, opts)
	}

	apiKey := opts.apiKey
	if apiKey == "" {
		key, err := promptAPIKey()
		if err != nil {
			return err
		}
		apiKey = key
	}

	cfg, _ := config.GetProvider(provider)
	cfg.Provider = provider
	cfg.APIKey = apiKey

	if err := c.syncProvider(cfg); err != nil {
		return err
	}

	if err := config.UpsertProvider(cfg); err != nil {
		return fmt.Errorf("cli: save provider %q: %w", provider, err)
	}

	c.log.Finfo("provider %q saved", provider)

	return nil
}

func (c *CLI) loginPeggForever(cmd *cobra.Command, out io.Writer, opts *loginOptions) error {
	ctx := cliContext(cmd)

	var cfg *pegglogin.Config
	if token := strings.TrimSpace(opts.apiKey); token != "" {
		cfg = &pegglogin.Config{
			Name:    pegglogin.ProviderName,
			Driver:  "openai",
			BaseURL: pegglogin.DefaultBaseURL,
			APIKey:  token,
			Timeout: pegglogin.DefaultTimeout,
		}
	} else {
		loginCfg, err := foreverLogin(ctx, pegglogin.Options{
			Device:    strings.TrimSpace(opts.device),
			Port:      opts.port,
			NoBrowser: opts.noBrowser,
			OnURL: func(authorizeURL string) {
				fmt.Fprintf(out, "Open this URL to log in to Pegg:\n%s\n\n", authorizeURL)
				fmt.Fprintln(out, "Waiting for browser approval...")
			},
		})
		if err != nil {
			return fmt.Errorf("cli: pegg login: %w", err)
		}
		cfg = loginCfg
	}

	if err := foreverVerify(ctx, cfg.BaseURL, cfg.APIKey, nil); err != nil {
		fmt.Fprintf(out, "Warning: could not verify the Pegg provider: %v; saving anyway\n", err)
	}

	if err := pegglogin.Apply(cfg); err != nil {
		return fmt.Errorf("cli: save Pegg provider: %w", err)
	}

	saved := config.LLMConfig{
		Provider: pegglogin.ProviderName,
		Driver:   cfg.Driver,
		BaseURL:  cfg.BaseURL,
		APIKey:   cfg.APIKey,
		Timeout:  cfg.Timeout,
	}
	if err := c.syncProvider(saved); err != nil {
		fmt.Fprintf(out, "Warning: Pegg provider saved but models could not be synced: %v\n", err)
	}

	providerName := cfg.Name
	if providerName == "" {
		providerName = pegglogin.ProviderName
	}
	fmt.Fprintf(out, "Logged in to Pegg\nprovider: %s\nbase URL: %s\n", providerName, cfg.BaseURL)
	return c.applyRecommendedDefaults(cmd, out, opts)
}

func (c *CLI) applyRecommendedDefaults(cmd *cobra.Command, out io.Writer, opts *loginOptions) error {
	if opts.noDefaults {
		fmt.Fprintln(out, "Skipped recommended defaults.")
		return nil
	}
	peggCfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(out, "Warning: could not read config for recommended defaults: %v\n", err)
		return nil
	}
	d, err := foreverDefaults(cliContext(cmd), pegglogin.DefaultsEndpoint(opts.defaultsURL), nil)
	if err != nil {
		fmt.Fprintf(out, "Warning: could not load recommended defaults: %v\n", err)
		return nil
	}
	report := pegglogin.ApplyDefaults(peggCfg, d, pegglogin.ProviderName)
	if report.Empty() {
		return nil
	}
	if len(report.Changes) > 0 {
		fmt.Fprintln(out, "Recommended defaults:")
		for _, change := range report.Changes {
			fmt.Fprintf(out, "  %s\n", change)
		}
	}
	if len(report.Skipped) > 0 {
		fmt.Fprintln(out, "Skipped:")
		for _, skipped := range report.Skipped {
			fmt.Fprintf(out, "  %s\n", skipped)
		}
	}
	apply := opts.applyDefaults
	if !apply {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprintln(out, "Run 'pegg login --provider pegg-forever --defaults' to apply them.")
			return nil
		}
		fmt.Fprint(out, "Apply these defaults? [Y/n] ")
		line, readErr := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
		if readErr != nil && strings.TrimSpace(line) == "" {
			return nil
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		apply = answer == "" || answer == "y" || answer == "yes"
	}
	if !apply {
		return nil
	}
	if err := config.Update(func(cfg *config.Config) error {
		pegglogin.ApplyDefaults(cfg, d, pegglogin.ProviderName)
		return nil
	}); err != nil {
		fmt.Fprintf(out, "Warning: could not apply recommended defaults: %v\n", err)
		return nil
	}
	fmt.Fprintln(out, "Applied recommended defaults.")
	return nil
}

func (c *CLI) syncProvider(cfg config.LLMConfig) error {
	loaded := make(chan llm.ModelsLoaded, 1)
	handler := func(ml llm.ModelsLoaded) {
		if ml.Provider == cfg.Provider {
			select {
			case loaded <- ml:
			default:
			}
		}
	}
	if err := c.bus.Subscribe(event.TopicModelsLoaded, handler); err != nil {
		return fmt.Errorf("cli: subscribe models loaded: %w", err)
	}
	defer c.bus.Unsubscribe(event.TopicModelsLoaded, handler)

	c.bus.Publish(event.TopicProviderAdded, cfg)

	select {
	case ml := <-loaded:
		if ml.Err != nil {
			return fmt.Errorf("cli: provider %q: %w", cfg.Provider, ml.Err)
		}
		return nil
	case <-time.After(35 * time.Second):
		return fmt.Errorf("cli: timed out syncing provider %q", cfg.Provider)
	}
}

func (c *CLI) selectProvider() (string, error) {
	names := llm.ListProviders()
	if len(names) == 0 {
		return "", errors.New("cli: no providers registered")
	}

	p := promptui.Select{
		Label: "Select provider",
		Items: names,
		Size:  10,
		Searcher: func(input string, index int) bool {
			provider := strings.ToLower(names[index])
			searchValue := strings.ToLower(input)
			return strings.Contains(provider, searchValue)
		},
	}

	_, result, err := p.Run()
	if err != nil {
		return "", fmt.Errorf("cli: select provider: %w", err)
	}
	return result, nil
}

func (c *CLI) promptAPIKey() (string, error) {
	p := promptui.Prompt{
		Label: "API key (optional)",
		Mask:  '*',
	}

	result, err := p.Run()
	if err != nil {
		return "", fmt.Errorf("cli: prompt api key: %w", err)
	}
	return result, nil
}

package update

import (
	"context"
	"fmt"
	"regexp"
	"runtime"

	"github.com/Masterminds/semver/v3"
	"github.com/creativeprojects/go-selfupdate"

	"github.com/peggco/pegg/internal/core/config"
)

const repoSlug = "peggco/pegg"

func AgentBinaryName(goos string, offline bool) string {
	name := "pegg"
	if offline {
		name = "pegg-offline"
	}
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

func AgentAssetNameFor(goos, goarch string, offline bool) string {
	ext := "tar.gz"
	if goos == "windows" {
		ext = "zip"
	}
	prefix := "pegg"
	if offline {
		prefix = "pegg-offline"
	}
	return fmt.Sprintf("%s_%s_%s.%s", prefix, goos, goarch, ext)
}

func AgentAssetName(goos, goarch string) string {
	return AgentAssetNameFor(goos, goarch, config.Offline)
}

func agentAssetsForVariant(goos, goarch string, offline bool) []string {
	return []string{`(?i)^` + regexp.QuoteMeta(AgentAssetNameFor(goos, goarch, offline)) + `$`}
}

func agentAssetsFor(goos, goarch string) []string {
	return agentAssetsForVariant(goos, goarch, config.Offline)
}

type Release struct {
	Version string
}

func newAgentUpdater() (*selfupdate.Updater, error) {
	return selfupdate.NewUpdater(selfupdate.Config{
		Filters: agentAssetsFor(runtime.GOOS, runtime.GOARCH),
	})
}

func DetectLatest(ctx context.Context) (*Release, bool, error) {
	updater, err := newAgentUpdater()
	if err != nil {
		return nil, false, fmt.Errorf("create updater: %w", err)
	}
	latest, found, err := updater.DetectLatest(ctx, selfupdate.ParseSlug(repoSlug))
	if err != nil {
		return nil, false, fmt.Errorf("detect latest: %w", err)
	}
	if !found {
		return nil, false, nil
	}
	return &Release{
		Version: latest.Version(),
	}, true, nil
}

func IsNewerThan(current, latest string) bool {
	cur, err := semver.NewVersion(current)
	if err != nil {
		return false
	}
	lat, err := semver.NewVersion(latest)
	if err != nil {
		return false
	}
	return lat.GreaterThan(cur)
}

func UpdateToLatest(ctx context.Context) error {
	updater, err := newAgentUpdater()
	if err != nil {
		return fmt.Errorf("create updater: %w", err)
	}
	latest, found, err := updater.DetectLatest(ctx, selfupdate.ParseSlug(repoSlug))
	if err != nil {
		return fmt.Errorf("detect latest: %w", err)
	}
	if !found {
		return fmt.Errorf("no release found")
	}

	exe, err := selfupdate.ExecutablePath()
	if err != nil {
		return fmt.Errorf("get executable path: %w", err)
	}

	if err := updater.UpdateTo(ctx, latest, exe); err != nil {
		return fmt.Errorf("update binary: %w", err)
	}

	return nil
}

func CurrentVersion() string {
	return config.AppVersion
}

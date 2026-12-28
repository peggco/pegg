package plugin

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/peggco/pegg/internal/command"
	pkgplugin "github.com/peggco/pegg/pkg/plugin"
)

func (m *Manager) registerSlashCommands(instance *PluginInstance) {
	if instance == nil {
		return
	}
	for _, spec := range instance.Commands {
		m.registerSlashCommand(instance.Name, spec, nil)
	}
}

func (m *Manager) registerSlashCommand(pluginName string, spec pkgplugin.CommandSpec, path []string) {
	first := firstField(spec.Use)
	if first == "" {
		return
	}
	nextPath := append(append([]string(nil), path...), first)
	if spec.Slash != nil {
		m.registerSlashSpec(pluginName, spec, nextPath)
	}
	for _, child := range spec.Children {
		m.registerSlashCommand(pluginName, child, nextPath)
	}
}

func (m *Manager) registerSlashSpec(pluginName string, spec pkgplugin.CommandSpec, path []string) {
	slash := spec.Slash
	name := strings.TrimSpace(slash.Name)
	if name == "" {
		name = firstField(spec.Use)
	}
	description := strings.TrimSpace(slash.Description)
	if description == "" {
		description = spec.Short
	}
	allowIdle := slash.AllowIdle
	allowRunning := slash.AllowRunning
	if !allowIdle && !allowRunning {
		allowIdle = true
		allowRunning = true
	}
	pathCopy := append([]string(nil), path...)
	cmd := command.Command{
		Name:            name,
		Description:     description,
		Source:          "plugin:" + pluginName,
		RequiresSession: slash.RequiresSession,
		AllowIdle:       allowIdle,
		AllowRunning:    allowRunning,
		Run: func(ctx context.Context, env command.Env, rawArgs string) (command.Result, error) {
			args, flags, err := parseSlashArgs(spec, rawArgs)
			if err != nil {
				return command.Result{}, err
			}
			out, err := m.RunCommand(ctx, pluginName, pathCopy, args, flags)
			if err != nil {
				return command.Result{}, err
			}
			return command.Result{Output: out}, nil
		},
	}
	if err := command.Register(cmd); err != nil {
		if m.log != nil {
			m.log.Fwarn("plugin: %s: slash command /%s: %v", pluginName, name, err)
		}
	}
}

func firstField(use string) string {
	fields := strings.Fields(use)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func parseSlashArgs(spec pkgplugin.CommandSpec, raw string) ([]string, map[string]string, error) {
	flags := make(map[string]string, len(spec.Flags))
	byName := make(map[string]pkgplugin.FlagSpec, len(spec.Flags)*2)
	for _, f := range spec.Flags {
		flags[f.Name] = f.Default
		byName[f.Name] = f
		if f.Shorthand != "" {
			byName[f.Shorthand] = f
		}
	}
	fields := strings.Fields(raw)
	args := make([]string, 0, len(fields))
	for i := 0; i < len(fields); i++ {
		tok := fields[i]
		if !strings.HasPrefix(tok, "-") || tok == "-" || tok == "--" {
			args = append(args, tok)
			continue
		}
		key := strings.TrimLeft(tok, "-")
		value := ""
		hasValue := false
		if idx := strings.IndexByte(key, '='); idx >= 0 {
			value = key[idx+1:]
			key = key[:idx]
			hasValue = true
		}
		f, ok := byName[key]
		if !ok {
			return nil, nil, fmt.Errorf("%w: unknown flag %s", command.ErrUsage, tok)
		}
		if f.Bool {
			if hasValue {
				if _, err := strconv.ParseBool(value); err != nil {
					return nil, nil, fmt.Errorf("%w: invalid value for --%s: %s", command.ErrUsage, f.Name, value)
				}
				flags[f.Name] = value
			} else {
				flags[f.Name] = "true"
			}
			continue
		}
		if !hasValue {
			if i+1 >= len(fields) {
				return nil, nil, fmt.Errorf("%w: flag --%s requires a value", command.ErrUsage, f.Name)
			}
			i++
			value = fields[i]
		}
		flags[f.Name] = value
	}
	if len(args) < spec.MinArgs {
		return nil, nil, fmt.Errorf("%w: /%s requires at least %d argument(s)", command.ErrUsage, firstField(spec.Use), spec.MinArgs)
	}
	if spec.MaxArgs > 0 && len(args) > spec.MaxArgs {
		return nil, nil, fmt.Errorf("%w: /%s accepts at most %d argument(s)", command.ErrUsage, firstField(spec.Use), spec.MaxArgs)
	}
	return args, flags, nil
}

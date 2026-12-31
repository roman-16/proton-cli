package config

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/roman-16/proton-cli/internal/bandwidth"
	"github.com/roman-16/proton-cli/internal/confirm"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/profile"
	"github.com/roman-16/proton-cli/internal/redact"
	"github.com/roman-16/proton-cli/internal/runlog"
	"github.com/roman-16/proton-cli/internal/ui"
)

const Name = "config.yaml"

const PathVar = "PROTON_CONFIG"

func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "proton-cli"), nil
}

type Settings struct {
	Output        string           `yaml:"output"`
	LogLevel      string           `yaml:"log-level"`
	Zone          string           `yaml:"zone"`
	UploadLimit   string           `yaml:"upload-limit"`
	DownloadLimit string           `yaml:"download-limit"`
	Quiet         *bool            `yaml:"quiet"`
	FullIDs       *bool            `yaml:"full-ids"`
	NoColor       *bool            `yaml:"no-color"`
	NoIDCache     *bool            `yaml:"no-id-cache"`
	NoInput       *bool            `yaml:"no-input"`
	NoLog         *bool            `yaml:"no-log"`
	NoUpdateCheck *bool            `yaml:"no-update-check"`
	Confirm       confirm.Document `yaml:"confirm"`
}

type File struct {
	Profile    string `yaml:"profile"`
	Settings   `yaml:",inline"`
	PerProfile map[string]Settings `yaml:"per-profile"`
}

type Source struct {
	Named   string
	Present bool
	Problem error
}

func (s Source) Describe() string {
	where := "default location"
	if s.Named != "" {
		where = "named by " + s.Named
	}
	switch {
	case s.Problem != nil:
		return where + ", ignored: " + s.Problem.Error()
	case s.Present:
		return where
	}
	return "none"
}

func (s Source) Ignoring(why error) Source {
	if s.Problem == nil {
		s.Problem = why
	}
	return s
}

func Path(flag string) (path string, from Source, err error) {
	if flag != "" {
		return flag, Source{Named: "--config"}, nil
	}
	if env := os.Getenv(PathVar); env != "" {
		return env, Source{Named: PathVar}, nil
	}
	dir, err := Dir()
	if err != nil {
		return "", Source{}, err
	}
	return filepath.Join(dir, Name), Source{}, nil
}

func Load(path string, from Source) (*File, Source, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if from.Named == "" {
				return nil, from, nil
			}
			return nil, from.Ignoring(errors.New("not there")), fmt.Errorf("could not read %s: %w", path, err)
		}
		return nil, from.Ignoring(redact.WithoutPath(err)), fmt.Errorf("could not read %s: %w", path, err)
	}
	from.Present = true
	var f File
	if err := yaml.NewDecoder(bytes.NewReader(b), yaml.Strict()).Decode(&f); err != nil {
		detail := yaml.FormatError(err, false, false)
		return nil, from.Ignoring(errors.New(detail)), fmt.Errorf("%s: %s", path, detail)
	}
	return &f, from, nil
}

type Flags struct {
	Config        string
	Profile       string
	Output        string
	LogLevel      string
	Confirm       string
	Zone          string
	UploadLimit   string
	DownloadLimit string
	Quiet         *bool
	FullIDs       *bool
	ForceColor    *bool
	NoColor       *bool
	NoIDCache     *bool
	NoInput       *bool
	NoLog         *bool
}

type Resolved struct {
	Profile       profile.Name
	Output        ui.Format
	Color         ui.Color
	Zone          string
	UploadLimit   int64
	DownloadLimit int64
	LogLevel      slog.Level
	Quiet         bool
	FullIDs       bool
	NoIDCache     bool
	NoInput       bool
	NoLog         bool
	NoUpdateCheck bool
	Confirm       confirm.Policy
	Source        Source
}

func Defaults() Resolved {
	return Resolved{Output: ui.FormatText, LogLevel: slog.LevelWarn, Zone: hostZone()}
}

func Profile(f *File, flag string) (profile.Name, error) {
	name := ""
	if f != nil {
		name = f.Profile
	}
	p, err := profile.Parse(firstNonEmpty(flag, os.Getenv("PROTON_PROFILE"), name))
	if err != nil {
		return profile.Name{}, errs.Problemf("%v.", err).Hint("profiles are named like `work` or `my-work.2`")
	}
	return p, nil
}

func Resolve(f *File, flags Flags) (Resolved, error) {
	var global, scoped Settings
	if f != nil {
		global = f.Settings
	}

	profileName, err := Profile(f, flags.Profile)
	if err != nil {
		return Resolved{}, err
	}
	if f != nil {
		scoped = f.PerProfile[profileName.String()]
	}

	format, err := ui.ParseFormat(firstNonEmpty(flags.Output, scoped.Output, global.Output))
	if err != nil {
		return Resolved{}, err
	}
	level, err := ui.ParseLogLevel(firstNonEmpty(
		flags.LogLevel, os.Getenv("PROTON_LOG_LEVEL"), scoped.LogLevel, global.LogLevel))
	if err != nil {
		return Resolved{}, err
	}
	policy, err := resolveConfirm(global, scoped, flags.Confirm)
	if err != nil {
		return Resolved{}, err
	}
	zone, err := resolveZone(global, scoped, flags.Zone)
	if err != nil {
		return Resolved{}, err
	}
	color, err := resolveColor(global, scoped, flags)
	if err != nil {
		return Resolved{}, err
	}
	upload, err := resolveLimit("upload-limit", flags.UploadLimit, scoped.UploadLimit, global.UploadLimit)
	if err != nil {
		return Resolved{}, err
	}
	download, err := resolveLimit("download-limit", flags.DownloadLimit, scoped.DownloadLimit, global.DownloadLimit)
	if err != nil {
		return Resolved{}, err
	}

	return Resolved{
		Profile:       profileName,
		Output:        format,
		Color:         color,
		Zone:          zone,
		UploadLimit:   upload,
		DownloadLimit: download,
		LogLevel:      level,
		Quiet:         firstSet(flags.Quiet, nil, scoped.Quiet, global.Quiet),
		FullIDs:       firstSet(flags.FullIDs, nil, scoped.FullIDs, global.FullIDs),
		NoIDCache:     IDCacheOff(f, profileName, flags.NoIDCache),
		NoInput:       firstSet(flags.NoInput, present("PROTON_NO_INPUT"), scoped.NoInput, global.NoInput),
		NoLog:         firstSet(flags.NoLog, present(NoLogVar), scoped.NoLog, global.NoLog),
		NoUpdateCheck: firstSet(nil, present("PROTON_NO_UPDATE_CHECK"), scoped.NoUpdateCheck, global.NoUpdateCheck),
		Confirm:       policy,
	}, nil
}

func resolveZone(global, scoped Settings, flag string) (string, error) {
	for _, named := range [][2]string{{"--zone", flag}, {"zone", scoped.Zone}, {"zone", global.Zone}} {
		source, value := named[0], named[1]
		if value == "" {
			continue
		}
		if _, err := time.LoadLocation(value); err != nil {
			return "", errs.Problemf("%s: %q is not an IANA time zone.", source, value).
				Hint("zones are named like `Europe/Vienna` or `UTC`")
		}
	}
	return firstNonEmpty(flag, envZone(), scoped.Zone, global.Zone, hostZone()), nil
}

func resolveLimit(key, flag, scoped, global string) (int64, error) {
	settled, found := int64(0), false
	for _, named := range [][2]string{{"--" + key, flag}, {key, scoped}, {key, global}} {
		source, value := named[0], named[1]
		if value == "" {
			continue
		}
		rate, err := bandwidth.Parse(value)
		if err != nil {
			return 0, errs.Problemf("%s: %q is not a rate.", source, value).
				Hint("rates are written like 500KB/s, 5MB/s or 1GB/s, or none for no cap")
		}
		if !found {
			settled, found = rate, true
		}
	}
	return settled, nil
}

func EnvColor() ui.Color {
	switch {
	case isSet("FORCE_COLOR"):
		return ui.ColorAlways
	case isSet("NO_COLOR"):
		return ui.ColorNever
	}
	return ui.ColorAuto
}

func resolveColor(global, scoped Settings, flags Flags) (ui.Color, error) {
	switch {
	case said(flags.NoColor) && said(flags.ForceColor):
		return ui.ColorAuto, errs.Problemf("--no-color and --force-color contradict each other.")
	case said(flags.NoColor):
		return ui.ColorNever, nil
	case said(flags.ForceColor):
		return ui.ColorAlways, nil
	case flags.NoColor != nil || flags.ForceColor != nil:
		return ui.ColorAuto, nil
	}
	if want := EnvColor(); want != ui.ColorAuto {
		return want, nil
	}
	for _, file := range []*bool{scoped.NoColor, global.NoColor} {
		if file == nil {
			continue
		}
		if *file {
			return ui.ColorNever, nil
		}
		return ui.ColorAuto, nil
	}
	return ui.ColorAuto, nil
}

func said(v *bool) bool { return v != nil && *v }

const ConfirmVar = "PROTON_CONFIRM"

const NoLogVar = "PROTON_NO_LOG"

const NoIDCacheVar = "PROTON_NO_ID_CACHE"

func IDCacheOff(f *File, name profile.Name, flag *bool) bool {
	var global, scoped *bool
	if f != nil {
		global, scoped = f.NoIDCache, f.PerProfile[name.String()].NoIDCache
	}
	return firstSet(flag, present(NoIDCacheVar), scoped, global)
}

func LogDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, runlog.DirName), nil
}

func resolveConfirm(global, scoped Settings, flag string) (confirm.Policy, error) {
	var policy confirm.Policy
	add := func(source confirm.Source, err error) error {
		if err != nil {
			return err
		}
		if len(source) > 0 {
			policy = append(policy, source)
		}
		return nil
	}
	for _, doc := range []confirm.Document{global.Confirm, scoped.Confirm} {
		if err := add(doc.Source()); err != nil {
			return nil, err
		}
	}
	for _, line := range []string{os.Getenv(ConfirmVar), flag} {
		if err := add(confirm.Parse(line)); err != nil {
			return nil, err
		}
	}
	return policy, nil
}

func present(name string) *bool {
	if !isSet(name) {
		return nil
	}
	yes := true
	return &yes
}

func isSet(name string) bool {
	_, ok := os.LookupEnv(name)
	return ok
}

func firstSet(vs ...*bool) bool {
	for _, v := range vs {
		if v != nil {
			return *v
		}
	}
	return false
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

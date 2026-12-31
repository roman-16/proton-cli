package account

import (
	"context"
	"net/url"
	"strconv"

	"github.com/roman-16/proton-cli/internal/fetch"
	"github.com/roman-16/proton-cli/internal/proton"
)

const (
	logsPath    = "/core/v4/logs/auth"
	logAuthPath = "/core/v4/settings/logauth"
)

// logsPageMax is how many events Proton returns for one request. Asking for
// more is answered with a 500 rather than with a shorter page.
const logsPageMax = 150

const (
	LogOff      = "off"
	LogOn       = "on"
	LogDetailed = "detailed"
)

// Proton's own numbering of the same three (SETTINGS_LOG_AUTH_STATE,
// packages/shared/lib/interfaces/UserSettings.ts).
const (
	logAuthDisabled = 0
	logAuthBasic    = 1
	logAuthAdvanced = 2
)

type SecurityLog struct {
	Level  string `json:"level"`
	Events int    `json:"events"`
}

type Event struct {
	Time       int64  `json:"time"`
	Event      string `json:"event"`
	Status     string `json:"status"`
	App        string `json:"app,omitempty"`
	IP         string `json:"ip,omitempty"`
	Device     string `json:"device,omitempty"`
	Location   string `json:"location,omitempty"`
	ISP        string `json:"isp,omitempty"`
	Protection string `json:"protection,omitempty"`
}

const (
	EventSuccess = "success"
	EventAttempt = "attempt"
	EventFailure = "failure"
)

type rawEvent struct {
	Time             int64
	Status           string
	Description      string
	IP               string
	AppVersion       string
	Device           string
	Location         string
	InternetProvider string
	ProtectionDesc   string
}

func (s *Service) SecurityLog(ctx context.Context) (*SecurityLog, error) {
	var (
		level string
		log   struct{ Total int }
	)
	if err := fetch.Together(ctx,
		func(ctx context.Context) error {
			var err error
			level, err = s.SecurityLogLevel(ctx)
			return err
		},
		func(ctx context.Context) error {
			return s.C.Decode(ctx, proton.Request{
				Method: "GET", Path: logsPath,
				Query: url.Values{"Page": {"0"}, "PageSize": {"1"}},
			}, &log)
		},
	); err != nil {
		return nil, err
	}
	return &SecurityLog{Level: level, Events: log.Total}, nil
}

func (s *Service) SecurityLogLevel(ctx context.Context) (string, error) {
	var env struct {
		UserSettings struct{ LogAuth int }
	}
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: settingsPath}, &env); err != nil {
		return "", err
	}
	return logLevel(env.UserSettings.LogAuth), nil
}

func (s *Service) SecurityLogEvents(ctx context.Context, page, size int) ([]Event, int, error) {
	return proton.Window(ctx, page, size, logsPageMax,
		func(ctx context.Context, p proton.Page[Event]) ([]Event, int, error) {
			var r struct {
				Total int
				Logs  []rawEvent
			}
			if err := s.C.Decode(ctx, proton.Request{
				Method: "GET", Path: logsPath,
				Query: url.Values{
					"Page":     {strconv.Itoa(p.Number)},
					"PageSize": {strconv.Itoa(p.Size)},
				},
			}, &r); err != nil {
				return nil, 0, err
			}
			out := make([]Event, 0, len(r.Logs))
			for _, l := range r.Logs {
				out = append(out, Event{
					Time:       l.Time,
					Event:      l.Description,
					Status:     l.Status,
					App:        l.AppVersion,
					IP:         l.IP,
					Device:     l.Device,
					Location:   l.Location,
					ISP:        l.InternetProvider,
					Protection: l.ProtectionDesc,
				})
			}
			return out, r.Total, nil
		})
}

func (s *Service) SecurityLogSet(ctx context.Context, level string) error {
	return s.C.Decode(ctx, proton.Request{
		Method: "PUT", Path: logAuthPath,
		Body: map[string]any{"LogAuth": logAuthValue(level)},
	}, nil)
}

func (s *Service) SecurityLogDelete(ctx context.Context) error {
	return s.C.Decode(ctx, proton.Request{Method: "DELETE", Path: logsPath}, nil)
}

func logLevel(state int) string {
	switch state {
	case logAuthBasic:
		return LogOn
	case logAuthAdvanced:
		return LogDetailed
	}
	return LogOff
}

func logAuthValue(level string) int {
	switch level {
	case LogOn:
		return logAuthBasic
	case LogDetailed:
		return logAuthAdvanced
	}
	return logAuthDisabled
}

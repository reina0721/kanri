// Package worker executes leased background jobs and recurring schedules.
package worker

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

const (
	DefaultGeneralConcurrency = 4
	DefaultMediaConcurrency   = 2
	DefaultHeavyConcurrency   = 2
	DefaultPollInterval       = 2 * time.Second
	maxGeneralConcurrency     = 256
	maxMediaConcurrency       = 64
	maxHeavyConcurrency       = 64
)

// GeneralSettings configures the general queue worker pool and schedule ticker.
type GeneralSettings struct {
	Enabled      bool
	Concurrency  int
	PollInterval time.Duration
}

// MediaSettings configures the dedicated media queue worker pool.
type MediaSettings struct {
	Concurrency  int
	PollInterval time.Duration
}

// HeavySettings configures the heavy queue worker pool and cron/interval scheduler.
type HeavySettings struct {
	Enabled      bool
	Concurrency  int
	PollInterval time.Duration
}

// LoadGeneralSettings parses configuration keys owned by system.jobs.general-worker.
func LoadGeneralSettings(ctx context.Context, section config.Section) (GeneralSettings, error) {
	if err := ctx.Err(); err != nil {
		return GeneralSettings{}, err
	}
	result := GeneralSettings{
		Enabled:      true,
		Concurrency:  DefaultGeneralConcurrency,
		PollInterval: DefaultPollInterval,
	}

	rawEnabled, _ := section.Lookup("JOBS_GENERAL_WORKER_ENABLED")
	switch strings.ToLower(strings.TrimSpace(rawEnabled)) {
	case "", "true", "1", "yes", "on":
		result.Enabled = true
	case "false", "0", "no", "off":
		result.Enabled = false
	default:
		return GeneralSettings{}, &config.FieldError{Field: "JOBS_GENERAL_WORKER_ENABLED"}
	}

	rawConcurrency, _ := section.Lookup("JOBS_GENERAL_CONCURRENCY")
	if trimmed := strings.TrimSpace(rawConcurrency); trimmed != "" {
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 || n > maxGeneralConcurrency {
			return GeneralSettings{}, &config.FieldError{Field: "JOBS_GENERAL_CONCURRENCY"}
		}
		result.Concurrency = n
	}

	rawPoll, _ := section.Lookup("JOBS_GENERAL_POLL_INTERVAL")
	if trimmed := strings.TrimSpace(rawPoll); trimmed != "" {
		d, err := time.ParseDuration(trimmed)
		if err != nil || d < time.Millisecond {
			return GeneralSettings{}, &config.FieldError{Field: "JOBS_GENERAL_POLL_INTERVAL"}
		}
		result.PollInterval = d
	}

	return result, ctx.Err()
}

// LoadMediaSettings parses configuration keys owned by system.jobs.media-worker.
func LoadMediaSettings(ctx context.Context, section config.Section) (MediaSettings, error) {
	if err := ctx.Err(); err != nil {
		return MediaSettings{}, err
	}
	result := MediaSettings{
		Concurrency:  DefaultMediaConcurrency,
		PollInterval: DefaultPollInterval,
	}

	rawConcurrency, _ := section.Lookup("JOBS_MEDIA_CONCURRENCY")
	if trimmed := strings.TrimSpace(rawConcurrency); trimmed != "" {
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 || n > maxMediaConcurrency {
			return MediaSettings{}, &config.FieldError{Field: "JOBS_MEDIA_CONCURRENCY"}
		}
		result.Concurrency = n
	}

	rawPoll, _ := section.Lookup("JOBS_MEDIA_POLL_INTERVAL")
	if trimmed := strings.TrimSpace(rawPoll); trimmed != "" {
		d, err := time.ParseDuration(trimmed)
		if err != nil || d < time.Millisecond {
			return MediaSettings{}, &config.FieldError{Field: "JOBS_MEDIA_POLL_INTERVAL"}
		}
		result.PollInterval = d
	}

	return result, ctx.Err()
}

// LoadHeavySettings parses configuration keys owned by system.jobs.heavy-worker.
func LoadHeavySettings(ctx context.Context, section config.Section) (HeavySettings, error) {
	if err := ctx.Err(); err != nil {
		return HeavySettings{}, err
	}
	result := HeavySettings{
		Enabled:      true,
		Concurrency:  DefaultHeavyConcurrency,
		PollInterval: DefaultPollInterval,
	}

	rawEnabled, _ := section.Lookup("JOBS_HEAVY_ENABLED")
	switch strings.ToLower(strings.TrimSpace(rawEnabled)) {
	case "", "true", "1", "yes", "on":
		result.Enabled = true
	case "false", "0", "no", "off":
		result.Enabled = false
	default:
		return HeavySettings{}, &config.FieldError{Field: "JOBS_HEAVY_ENABLED"}
	}

	rawConcurrency, _ := section.Lookup("JOBS_HEAVY_CONCURRENCY")
	if trimmed := strings.TrimSpace(rawConcurrency); trimmed != "" {
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 1 || n > maxHeavyConcurrency {
			return HeavySettings{}, &config.FieldError{Field: "JOBS_HEAVY_CONCURRENCY"}
		}
		result.Concurrency = n
	}

	rawPoll, _ := section.Lookup("JOBS_HEAVY_POLL_INTERVAL")
	if trimmed := strings.TrimSpace(rawPoll); trimmed != "" {
		d, err := time.ParseDuration(trimmed)
		if err != nil || d < time.Millisecond {
			return HeavySettings{}, &config.FieldError{Field: "JOBS_HEAVY_POLL_INTERVAL"}
		}
		result.PollInterval = d
	}

	return result, ctx.Err()
}

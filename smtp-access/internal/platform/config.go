package platform

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

// Config reads settings from the environment. It collects all faults, so one start shows each of them.
type Config struct {
	lookup func(name string) (string, bool)
	faults []error
}

// NewConfig uses os.LookupEnv, or a replacement in a test.
func NewConfig(lookup func(name string) (string, bool)) *Config {
	return &Config{lookup: lookup}
}

// Required reads a setting that has no default.
func (c *Config) Required(name string) string {
	value, _ := c.lookup(name)
	if strings.TrimSpace(value) == "" {
		c.fault(name, errors.New("set a value"))
	}
	return value
}

// Optional reads a setting that has a default.
func (c *Config) Optional(name, standard string) string {
	if value, found := c.lookup(name); found && value != "" {
		return value
	}
	return standard
}

// LogLevel reads F2_LOG_LEVEL: debug, info, warn or error.
func (c *Config) LogLevel() slog.Level {
	var level slog.Level
	if err := level.UnmarshalText([]byte(c.Optional("F2_LOG_LEVEL", "info"))); err != nil {
		c.fault("F2_LOG_LEVEL", errors.New("use debug, info, warn or error"))
	}
	return level
}

// Err returns all faults together, or nil. The text never has the value of a setting, because it can be a secret.
func (c *Config) Err() error {
	return errors.Join(c.faults...)
}

func (c *Config) fault(name string, err error) {
	c.faults = append(c.faults, fmt.Errorf("setting %s: %w", name, err))
}

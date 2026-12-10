package exchangerate

import (
	"fmt"
	"math"
)

// Config is the exchangeRates section of config.yaml: whether this deployment keeps the
// Customs exchange rates, and how far a rate may move in one update. Only an agency keeps them.
type Config struct {
	// Enabled serves the admin routes that list and replace the rates. Off by default.
	Enabled bool `yaml:"enabled"`
	// MaxChangePercent is how far, in percent either way, a currency's rate may move in one
	// update before the update is held back as an anomaly. 0, the default, means
	// DefaultMaxChangePercent.
	MaxChangePercent float64 `yaml:"maxChangePercent"`
}

// Validate checks the configuration. MaxChangePercent must be a finite number of 0 or more:
// YAML's .nan and .inf parse as floats, and the service could not compare a change with them.
func (c Config) Validate() error {
	if math.IsNaN(c.MaxChangePercent) || math.IsInf(c.MaxChangePercent, 0) {
		return fmt.Errorf("exchangeRates.maxChangePercent must be a finite number, got %v", c.MaxChangePercent)
	}
	if c.MaxChangePercent < 0 {
		return fmt.Errorf("exchangeRates.maxChangePercent must not be negative, got %v", c.MaxChangePercent)
	}
	return nil
}

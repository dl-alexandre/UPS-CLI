package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config holds the complete application configuration
type Config struct {
	API   APIConfig   `mapstructure:"api"`
	Cache CacheConfig `mapstructure:"cache"`
	UPS   UPSConfig   `mapstructure:"ups"`
}

// APIConfig holds API-related configuration
type APIConfig struct {
	URL     string `mapstructure:"url"`
	Timeout int    `mapstructure:"timeout"`
	Key     string `mapstructure:"key"`
}

// CacheConfig holds caching configuration
type CacheConfig struct {
	Enabled bool          `mapstructure:"enabled"`
	Dir     string        `mapstructure:"dir"`
	TTL     time.Duration `mapstructure:"ttl"`
}

// UPSConfig holds UPS-specific OAuth and API configuration
type UPSConfig struct {
	ClientID     string `mapstructure:"client_id"`
	ClientSecret string `mapstructure:"client_secret"`
	Env          string `mapstructure:"env"`
	BaseURL      string `mapstructure:"base_url"`
	Locale       string `mapstructure:"locale"`
}

// Flags holds command-line flag values
type Flags struct {
	ConfigFile string
	APIURL     string
	Timeout    int
	NoCache    bool
	CacheDir   string
	CacheTTL   int
	Verbose    bool
	Debug      bool
	Format     string
}

// default values
const (
	DefaultAPIURL     = "https://api.example.com"
	DefaultTimeout    = 30
	DefaultCacheTTL   = 60 * time.Minute
	DefaultConfigName = "config"
	DefaultConfigType = "yaml"

	// UPS defaults
	UPSProductionURL = "https://onlinetools.ups.com/api"
	UPSSandboxURL    = "https://wwwcie.ups.com/api"
)

// Load loads configuration from file and environment variables
func Load(flags Flags) (*Config, error) {
	v := viper.New()

	// Set defaults
	v.SetDefault("api.url", DefaultAPIURL)
	v.SetDefault("api.timeout", DefaultTimeout)
	v.SetDefault("cache.enabled", true)
	v.SetDefault("cache.ttl", DefaultCacheTTL)
	v.SetDefault("ups.env", "production")
	v.SetDefault("ups.locale", "en_US")

	// Set config file if provided
	if flags.ConfigFile != "" {
		v.SetConfigFile(flags.ConfigFile)
	} else {
		// Look for config in standard locations
		configDir := getConfigDir()
		v.AddConfigPath(configDir)
		v.SetConfigName(DefaultConfigName)
		v.SetConfigType(DefaultConfigType)
	}

	// Read environment variables
	v.SetEnvPrefix("ups")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// Read config file (optional)
	if err := v.ReadInConfig(); err != nil {
		var notFoundErr viper.ConfigFileNotFoundError
		if !errors.As(err, &notFoundErr) {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
		// Config file not found; use defaults and flags
	}

	// Override with flags
	if flags.APIURL != "" {
		v.Set("api.url", flags.APIURL)
	}
	if flags.Timeout != 0 {
		v.Set("api.timeout", flags.Timeout)
	}
	if flags.NoCache {
		v.Set("cache.enabled", false)
	}
	if flags.CacheDir != "" {
		v.Set("cache.dir", flags.CacheDir)
	}
	if flags.CacheTTL != 0 {
		v.Set("cache.ttl", time.Duration(flags.CacheTTL)*time.Minute)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Set default cache directory if not specified
	if cfg.Cache.Dir == "" {
		cfg.Cache.Dir = filepath.Join(getConfigDir(), "cache")
	}

	// Resolve UPS base URL based on environment
	if cfg.UPS.BaseURL == "" {
		if strings.EqualFold(strings.TrimSpace(cfg.UPS.Env), "sandbox") {
			cfg.UPS.BaseURL = UPSSandboxURL
		} else {
			cfg.UPS.BaseURL = UPSProductionURL
		}
	}

	// Ensure cache directory exists if caching is enabled
	if cfg.Cache.Enabled {
		if err := os.MkdirAll(cfg.Cache.Dir, 0755); err != nil {
			return nil, fmt.Errorf("failed to create cache directory: %w", err)
		}
	}

	return &cfg, nil
}

// getConfigDir returns the platform-specific config directory
func getConfigDir() string {
	// Check XDG_CONFIG_HOME first
	if xdgConfig := os.Getenv("XDG_CONFIG_HOME"); xdgConfig != "" {
		return filepath.Join(xdgConfig, "ups")
	}

	// Use OS-specific config directory
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}

	return filepath.Join(home, ".config", "ups")
}

// Save saves the configuration to the default config file
func Save(cfg *Config) error {
	v := viper.New()

	// Set values
	v.Set("api", cfg.API)
	v.Set("cache", cfg.Cache)
	v.Set("ups", cfg.UPS)

	// Ensure config directory exists
	configDir := getConfigDir()
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	// Write config file
	configFile := filepath.Join(configDir, DefaultConfigName+"."+DefaultConfigType)
	v.SetConfigFile(configFile)

	if err := v.WriteConfig(); err != nil {
		return fmt.Errorf("failed to write config: %w", err)
	}

	return nil
}

// IsCacheEnabled returns whether caching is enabled
func (c *Config) IsCacheEnabled() bool {
	return c.Cache.Enabled
}

// GetCacheDir returns the cache directory path
func (c *Config) GetCacheDir() string {
	return c.Cache.Dir
}

// GetCacheTTL returns the cache TTL
func (c *Config) GetCacheTTL() time.Duration {
	return c.Cache.TTL
}

// UPSConfig returns the UPS configuration
func (c *Config) UPSF() UPSConfig {
	return c.UPS
}

package geoip

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// MaxIntervalHours is the largest accepted update interval (10 years).
const MaxIntervalHours = 87600

// ConfigStore is the subset of the store used by the updater.
type ConfigStore interface {
	GetConfig(ctx context.Context, key, fallback string) (string, error)
	SetConfig(ctx context.Context, key, value string) error
	SetConfigs(ctx context.Context, values map[string]string) error
}

// Config describes one managed geographic database.
type Config struct {
	Type                string `json:"type"`
	DownloadURL         string `json:"downloadURL"`
	UpdateIntervalHours int    `json:"updateIntervalHours"`
	LastSuccessAt       string `json:"lastSuccessAt"`
}

// ValidType reports whether kind is a supported database type.
func ValidType(kind string) bool { return kind == "ipdb" || kind == "mmdb" }

// Validate checks user-editable fields.
func (c Config) Validate() error {
	if !ValidType(c.Type) {
		return errors.New("unsupported database type")
	}
	if c.UpdateIntervalHours < 0 || c.UpdateIntervalHours > MaxIntervalHours {
		return fmt.Errorf("update interval must be between 0 and %d hours", MaxIntervalHours)
	}
	if c.DownloadURL != "" {
		u, err := url.Parse(c.DownloadURL)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Fragment != "" {
			return errors.New("download URL must be an HTTP(S) URL without credentials or a fragment")
		}
	}
	return nil
}

// LoadConfig reads the persisted configuration for kind.
func LoadConfig(ctx context.Context, st ConfigStore, kind string) (Config, error) {
	c := Config{Type: kind, UpdateIntervalHours: 24}
	if !ValidType(kind) {
		return c, errors.New("unsupported database type")
	}
	for _, entry := range []struct {
		key    string
		target *string
	}{
		{kind + "DownloadURL", &c.DownloadURL},
		{kind + "LastSuccessAt", &c.LastSuccessAt},
	} {
		value, err := st.GetConfig(ctx, entry.key, "")
		if err != nil {
			return c, err
		}
		*entry.target = value
	}
	interval, err := st.GetConfig(ctx, kind+"UpdateIntervalHours", "")
	if err != nil {
		return c, err
	}
	if interval != "" {
		value, err := strconv.Atoi(interval)
		if err != nil {
			return c, fmt.Errorf("invalid persisted update interval: %w", err)
		}
		c.UpdateIntervalHours = value
	}
	return c, c.Validate()
}

// SaveConfig persists user-editable fields atomically.
func SaveConfig(ctx context.Context, st ConfigStore, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	return st.SetConfigs(ctx, map[string]string{
		c.Type + "DownloadURL":         c.DownloadURL,
		c.Type + "UpdateIntervalHours": strconv.Itoa(c.UpdateIntervalHours),
	})
}

// SaveSuccess records the newest successfully published database time.
func SaveSuccess(ctx context.Context, st ConfigStore, kind string, at time.Time) error {
	if !ValidType(kind) {
		return errors.New("unsupported database type")
	}
	return st.SetConfig(ctx, kind+"LastSuccessAt", at.UTC().Format(time.RFC3339Nano))
}

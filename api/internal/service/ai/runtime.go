package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
)

var defaultProvider Provider = OpenAICompatibleProvider{}

func LoadRuntimeConfig() (ProviderConfig, error) {
	if err := ensureAISettingSchema(); err != nil {
		return ProviderConfig{}, err
	}
	current, err := dbmodel.AISettingInfo(invoker.Db)
	if err != nil {
		return ProviderConfig{}, err
	}
	if current.ID == 0 || current.Enabled == 0 {
		return ProviderConfig{}, fmt.Errorf("ai setting is disabled")
	}
	return ProviderConfig{
		BaseURL:            strings.TrimSpace(current.BaseURL),
		ProxyURL:           current.GetProxyURL(),
		APIKey:             strings.TrimSpace(current.GetAPIKey()),
		Model:              strings.TrimSpace(current.Model),
		TimeoutSeconds:     current.TimeoutSeconds,
		DefaultTemperature: current.DefaultTemperature,
		DefaultMaxTokens:   current.DefaultMaxTokens,
		MaxInputBytes:      current.MaxInputBytes,
	}, nil
}

// loadEnabledConfig also requires the parts a request cannot do without
func loadEnabledConfig() (ProviderConfig, error) {
	cfg, err := LoadRuntimeConfig()
	if err != nil {
		return ProviderConfig{}, err
	}
	if cfg.APIKey == "" || cfg.Model == "" {
		return ProviderConfig{}, fmt.Errorf("ai setting is incomplete")
	}
	return cfg, nil
}

func CompleteText(ctx context.Context, messages []Message, options CompletionOptions) (string, error) {
	cfg, err := LoadRuntimeConfig()
	if err != nil {
		return "", err
	}
	return defaultProvider.CompleteText(ctx, cfg, messages, options)
}

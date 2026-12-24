package service

import (
	"bytes"
	"math"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func normalizeGroupAnthropicTemperatureCompat(platform string, cfg GroupAnthropicTemperatureCompat) (GroupAnthropicTemperatureCompat, error) {
	if platform != PlatformAnthropic {
		return GroupAnthropicTemperatureCompat{}, nil
	}
	if math.IsNaN(cfg.Temperature) || math.IsInf(cfg.Temperature, 0) || cfg.Temperature < 0 || cfg.Temperature > 1 {
		return cfg, infraerrors.BadRequest("INVALID_ANTHROPIC_TEMPERATURE_COMPAT", "temperature must be between 0 and 1")
	}
	if cfg.Remove {
		models, err := normalizeGroupModelAllowlist(GroupModelAllowlist{Models: cfg.Models})
		if err != nil {
			return cfg, err
		}
		cfg.Models = models.Models
		if cfg.Enabled && !cfg.AllModels && len(cfg.Models) == 0 {
			return cfg, infraerrors.BadRequest("INVALID_ANTHROPIC_TEMPERATURE_COMPAT", "select at least one model to remove temperature")
		}
	}
	return cfg, nil
}

// Match the client model before channel and account mappings.
func temperatureRequestModel(c *gin.Context, body []byte) string {
	if c.Request != nil {
		ctx := c.Request.Context()
		if model, ok := RequestedPublicModelFromContext(ctx); ok {
			return model
		}
		if model, _ := ctx.Value(ctxkey.Model).(string); model != "" {
			return model
		}
	}
	return gjson.GetBytes(body, "model").String()
}

// The second result prevents OAuth from adding a default, even on omitted input.
func applyGroupAnthropicTemperatureCompat(c *gin.Context, body []byte) ([]byte, bool) {
	if c == nil {
		return body, false
	}
	value, _ := c.Get("api_key")
	key, _ := value.(*APIKey)
	if key == nil || key.Group == nil || key.Group.Platform != PlatformAnthropic {
		return body, false
	}
	cfg := key.Group.AnthropicTemperatureCompat
	if !cfg.Enabled {
		return body, false
	}
	if cfg.Remove {
		if !cfg.AllModels {
			model := temperatureRequestModel(c, body)
			if model == "" || !(GroupModelAllowlist{Enabled: true, Models: cfg.Models}).Allows(model) {
				return body, false
			}
		}
		converted, _ := deleteJSONPathBytes(body, "temperature")
		return converted, true
	}
	temperature := gjson.GetBytes(body, "temperature")
	// Keep omitted values and invalid types for the existing request validation.
	if temperature.Type != gjson.Number || temperature.Float() == cfg.Temperature {
		return body, false
	}
	converted, err := sjson.SetBytes(body, "temperature", cfg.Temperature)
	if err != nil {
		return body, false
	}
	return converted, false
}

func applyParsedGroupAnthropicTemperatureCompat(c *gin.Context, parsed *ParsedRequest) (bool, error) {
	body := parsed.Body.Bytes()
	converted, omit := applyGroupAnthropicTemperatureCompat(c, body)
	if bytes.Equal(body, converted) {
		return omit, nil
	}
	return omit, parsed.ReplaceBody(converted)
}

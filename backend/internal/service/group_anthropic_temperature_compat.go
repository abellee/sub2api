package service

import (
	"bytes"
	"math"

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
	return cfg, nil
}

func applyGroupAnthropicTemperatureCompat(c *gin.Context, body []byte) []byte {
	if c == nil {
		return body
	}
	value, _ := c.Get("api_key")
	key, _ := value.(*APIKey)
	if key == nil || key.Group == nil || key.Group.Platform != PlatformAnthropic {
		return body
	}
	cfg := key.Group.AnthropicTemperatureCompat
	temperature := gjson.GetBytes(body, "temperature")
	// Keep omitted values and invalid types for the existing request validation.
	if !cfg.Enabled || temperature.Type != gjson.Number || temperature.Float() == cfg.Temperature {
		return body
	}
	converted, err := sjson.SetBytes(body, "temperature", cfg.Temperature)
	if err != nil {
		return body
	}
	return converted
}

func applyParsedGroupAnthropicTemperatureCompat(c *gin.Context, parsed *ParsedRequest) error {
	body := parsed.Body.Bytes()
	converted := applyGroupAnthropicTemperatureCompat(c, body)
	if bytes.Equal(body, converted) {
		return nil
	}
	return parsed.ReplaceBody(converted)
}

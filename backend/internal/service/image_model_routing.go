package service

import (
	"context"
	"strings"
	"unicode"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const AccountExtraImageModelRouting = "image_model_routing"

// Image model rules are stored in extra, separate from the scheduler's model list.
func validateImageModelRouting(extra map[string]any) error {
	raw, present := extra[AccountExtraImageModelRouting]
	if !present {
		return nil
	}
	config, _ := raw.(map[string]any)
	switch config["mode"] {
	case "off", "auto":
		delete(config, "rules")
		return nil
	case "custom":
	default:
		return infraerrors.BadRequest("INVALID_IMAGE_MODEL_ROUTING", "invalid image model routing mode")
	}
	rules, _ := config["rules"].([]any)
	if len(rules) == 0 {
		return infraerrors.BadRequest("INVALID_IMAGE_MODEL_ROUTING", "at least one image model rule is required")
	}
	seen := make(map[[2]string]bool, len(rules))
	for _, entry := range rules {
		rule, _ := entry.(map[string]any)
		for _, field := range []string{"model", "target"} {
			name, _ := rule[field].(string)
			name = strings.TrimSpace(name)
			if name == "" || strings.ContainsAny(name, "*?#\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
				return infraerrors.BadRequest("INVALID_IMAGE_MODEL_ROUTING", "image model rules require exact model names")
			}
			rule[field] = name
		}
		model := rule["model"].(string)
		size, _ := rule["size"].(string)
		size = strings.ToUpper(strings.TrimSpace(size))
		if !isImageModelTier(size) {
			return infraerrors.BadRequest("INVALID_IMAGE_MODEL_ROUTING", "invalid image resolution")
		}
		key := [2]string{model, size}
		if seen[key] {
			return infraerrors.BadRequest("INVALID_IMAGE_MODEL_ROUTING", "duplicate image model and resolution")
		}
		seen[key] = true
		rule["size"] = size
	}
	return nil
}

func isImageModelTier(size string) bool {
	switch size {
	case "1K", "2K", "4K", "8K":
		return true
	}
	return false
}

// Do not use billing defaults here. Missing sizes and "auto" must keep the normal model.
func imageModelTier(size string) string {
	size = strings.ToUpper(strings.TrimSpace(size))
	if isImageModelTier(size) {
		return size
	}
	w, h, ok := parseImageBillingDimensions(size)
	if !ok {
		return ""
	}
	switch edge := max(w, h); {
	case edge <= 1024:
		return "1K"
	case edge <= 2048:
		return "2K"
	case edge <= 4096:
		return "4K"
	case edge <= 8192:
		return "8K"
	}
	return ""
}

type requiredImageVariantKey struct{}

// WithRequiredImageVariant keeps the public model for eligibility checks but
// excludes accounts that would silently fall back to the base model.
func WithRequiredImageVariant(ctx context.Context, tier string) context.Context {
	return context.WithValue(ctx, requiredImageVariantKey{}, tier)
}

func (a *Account) GetMappedImageModel(model, size string) string {
	if variant := a.imageModelVariant(model, size); variant != "" {
		return variant
	}
	return a.GetMappedModel(model)
}

func (a *Account) imageModelVariant(model, size string) string {
	if size == "" {
		return ""
	}
	cfg, _ := a.Extra[AccountExtraImageModelRouting].(map[string]any)
	mode, _ := cfg["mode"].(string)
	if cfg == nil && a.Platform == PlatformGemini && a.Type == AccountTypeAPIKey {
		mode = "auto"
	}
	if mode == "" || mode == "off" {
		return ""
	}
	tier := imageModelTier(size)
	if tier == "" {
		return ""
	}
	switch mode {
	case "auto":
		// Only the account's explicit list advertises variants. Leave fixed aliases intact.
		mapping, _ := a.Credentials["model_mapping"].(map[string]any)
		if mapping[model] != model {
			return ""
		}
		if i := strings.LastIndexByte(model, '-'); i >= 0 && isImageModelTier(strings.ToUpper(model[i+1:])) {
			return ""
		}
		target, _ := mapping[model+"-"+strings.ToLower(tier)].(string)
		return strings.TrimSpace(target)
	case "custom":
		rules, _ := cfg["rules"].([]any)
		for _, entry := range rules {
			rule, _ := entry.(map[string]any)
			if rule["model"] == model && rule["size"] == tier {
				target, _ := rule["target"].(string)
				return target
			}
		}
	}
	return ""
}

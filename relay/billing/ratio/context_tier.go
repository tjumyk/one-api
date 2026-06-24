package ratio

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// azureOpenAI272KContextTier: OpenAI/Azure 1.05M-window models (gpt-5.4, gpt-5.4-pro, gpt-5.5, gpt-5.5-pro).
// Input >272K → 2x prompt/cached, 1.5x completion for the full request.
var azureOpenAI272KContextTier = &ContextTier{
	Threshold:            272000,
	NormalMultiplier:     2,
	CachedMultiplier:     2,
	CompletionMultiplier: 1.5,
}

// ContextTier applies extra multipliers when prompt token count exceeds Threshold.
// Used for Azure-style pricing (e.g. gpt-5.5: >272K input → 2x prompt/cached, 1.5x completion).
// Tier is evaluated per request on actual/estimated prompt tokens (full conversation in each call).
type ContextTier struct {
	Threshold            int     `json:"threshold"`
	NormalMultiplier     float64 `json:"normal_multiplier"`
	CachedMultiplier     float64 `json:"cached_multiplier"`
	CompletionMultiplier float64 `json:"completion_multiplier"`
}

// EffectiveBillingRates are the ratios used in quota = f(prompt, completion, cached).
type EffectiveBillingRates struct {
	ModelRatio      float64
	CachedRatio     float64
	CompletionRatio float64
	LongContext     bool
}

func normalizeModelName(name string) string {
	if strings.HasPrefix(name, "qwen-") && strings.HasSuffix(name, "-internet") {
		return strings.TrimSuffix(name, "-internet")
	}
	if strings.HasPrefix(name, "command-") && strings.HasSuffix(name, "-internet") {
		return strings.TrimSuffix(name, "-internet")
	}
	return name
}

func ratioLookupKeys(name string, channelType int) []string {
	name = normalizeModelName(name)
	folded := strings.ToLower(name)
	seen := make(map[string]struct{})
	var keys []string
	add := func(k string) {
		if k == "" {
			return
		}
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	add(fmt.Sprintf("%s(%d)", name, channelType))
	add(fmt.Sprintf("%s(%d)", folded, channelType))
	add(name)
	add(folded)
	return keys
}

func lookupModelRatioDetail(name string, channelType int) (ModelRatioDetail, bool) {
	for _, key := range ratioLookupKeys(name, channelType) {
		if detail, ok := ModelRatio[key]; ok {
			return detail, true
		}
		if detail, ok := DefaultModelRatio[key]; ok {
			return detail, true
		}
	}
	return ModelRatioDetail{}, false
}

func lookupCompletionRatio(name string, channelType int) (float64, bool) {
	for _, key := range ratioLookupKeys(name, channelType) {
		if ratio, ok := CompletionRatio[key]; ok {
			return ratio, true
		}
		if ratio, ok := DefaultCompletionRatio[key]; ok {
			return ratio, true
		}
	}
	return 0, false
}

func parseThreshold(raw interface{}) int {
	switch v := raw.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		i, _ := v.Int64()
		return int(i)
	default:
		return 0
	}
}

func parseContextTier(raw map[string]interface{}) *ContextTier {
	if raw == nil {
		return nil
	}
	tier := &ContextTier{}
	if v, ok := raw["threshold"]; ok {
		tier.Threshold = parseThreshold(v)
	}
	if v, ok := raw["normal_multiplier"].(float64); ok {
		tier.NormalMultiplier = v
	}
	if v, ok := raw["cached_multiplier"].(float64); ok {
		tier.CachedMultiplier = v
	}
	if v, ok := raw["completion_multiplier"].(float64); ok {
		tier.CompletionMultiplier = v
	}
	if tier.Threshold <= 0 {
		return nil
	}
	if tier.NormalMultiplier == 0 {
		tier.NormalMultiplier = 1
	}
	if tier.CachedMultiplier == 0 {
		tier.CachedMultiplier = 1
	}
	if tier.CompletionMultiplier == 0 {
		tier.CompletionMultiplier = 1
	}
	return tier
}

func parseModelRatioDetail(v map[string]interface{}) ModelRatioDetail {
	detail := ModelRatioDetail{}
	if nr, ok := v["normal_ratio"].(float64); ok {
		detail.NormalRatio = nr
	}
	if cr, ok := v["cached_ratio"].(float64); ok {
		detail.CachedRatio = cr
	}
	if ct, ok := v["context_tier"].(map[string]interface{}); ok {
		detail.ContextTier = parseContextTier(ct)
	}
	return detail
}

func mergeModelRatioDetail(parsed ModelRatioDetail, model string) ModelRatioDetail {
	if parsed.CachedRatio == 0 && parsed.NormalRatio != 0 {
		parsed.CachedRatio = parsed.NormalRatio
	}
	def, ok := lookupModelRatioDetail(model, 0)
	if !ok {
		return parsed
	}
	if parsed.CachedRatio == 0 {
		parsed.CachedRatio = def.CachedRatio
	}
	if parsed.ContextTier == nil && def.ContextTier != nil {
		parsed.ContextTier = def.ContextTier
	}
	return parsed
}

// CalculateQuota computes billed quota from token usage and effective rates.
func CalculateQuota(promptTokens, completionTokens, cachedTokens int, bill EffectiveBillingRates, groupRatio float64) int64 {
	effectiveRatio := bill.ModelRatio * groupRatio
	quota := (float64(promptTokens-cachedTokens) + float64(completionTokens)*bill.CompletionRatio) * effectiveRatio
	quota += float64(cachedTokens) * bill.CachedRatio
	return int64(math.Ceil(quota))
}

// GetEffectiveBillingRates returns model/cached/completion ratios after optional long-context tier.
func GetEffectiveBillingRates(name string, channelType int, promptTokens int) EffectiveBillingRates {
	detail, ok := lookupModelRatioDetail(name, channelType)
	if !ok {
		return EffectiveBillingRates{
			ModelRatio:      GetModelRatio(name, channelType),
			CachedRatio:     GetModelCachedRatio(name, channelType),
			CompletionRatio: GetCompletionRatio(name, channelType),
		}
	}
	rates := EffectiveBillingRates{
		ModelRatio:      detail.NormalRatio,
		CachedRatio:     detail.CachedRatio,
		CompletionRatio: GetCompletionRatio(name, channelType),
	}
	if detail.ContextTier != nil && promptTokens > detail.ContextTier.Threshold {
		rates.LongContext = true
		rates.ModelRatio *= detail.ContextTier.NormalMultiplier
		rates.CachedRatio *= detail.ContextTier.CachedMultiplier
		rates.CompletionRatio *= detail.ContextTier.CompletionMultiplier
	}
	return rates
}

package ratio

import "testing"

func TestGetEffectiveBillingRates_azure272KModels(t *testing.T) {
	backup := ModelRatio
	defer func() { ModelRatio = backup }()

	ModelRatio = map[string]ModelRatioDetail{
		"gpt-5.4":     {NormalRatio: 1.25, CachedRatio: 0.125, ContextTier: azureOpenAI272KContextTier},
		"gpt-5.4-pro": {NormalRatio: 15, CachedRatio: 1.5, ContextTier: azureOpenAI272KContextTier},
		"gpt-5.5":     {NormalRatio: 2.5, CachedRatio: 0.25, ContextTier: azureOpenAI272KContextTier},
		"gpt-5.5-pro": {NormalRatio: 15, CachedRatio: 1.5, ContextTier: azureOpenAI272KContextTier},
	}
	CompletionRatio = map[string]float64{
		"gpt-5.4": 6, "gpt-5.4-pro": 6, "gpt-5.5": 6, "gpt-5.5-pro": 6,
	}

	for _, model := range []string{"gpt-5.4", "gpt-5.4-pro", "gpt-5.5", "gpt-5.5-pro"} {
		short := GetEffectiveBillingRates(model, 0, 12000)
		if short.LongContext {
			t.Fatalf("%s: expected short context", model)
		}
		long := GetEffectiveBillingRates(model, 0, 272001)
		if !long.LongContext {
			t.Fatalf("%s: expected long context", model)
		}
		if long.ModelRatio != short.ModelRatio*2 {
			t.Fatalf("%s long model ratio: got %v want %v", model, long.ModelRatio, short.ModelRatio*2)
		}
		if long.CompletionRatio != short.CompletionRatio*1.5 {
			t.Fatalf("%s long completion ratio: got %v want %v", model, long.CompletionRatio, short.CompletionRatio*1.5)
		}
	}
}

func TestGetEffectiveBillingRates_shortAndLong(t *testing.T) {
	backup := ModelRatio
	defer func() { ModelRatio = backup }()

		ModelRatio = map[string]ModelRatioDetail{
		"gpt-5.5": {
			NormalRatio: 2.5,
			CachedRatio: 0.25,
			ContextTier: azureOpenAI272KContextTier,
		},
	}
	CompletionRatio = map[string]float64{"gpt-5.5": 6}

	short := GetEffectiveBillingRates("gpt-5.5", 0, 12000)
	if short.LongContext {
		t.Fatal("expected short context")
	}
	if short.ModelRatio != 2.5 || short.CachedRatio != 0.25 || short.CompletionRatio != 6 {
		t.Fatalf("short rates: %+v", short)
	}

	at := GetEffectiveBillingRates("gpt-5.5", 0, 272000)
	if at.LongContext {
		t.Fatal("272000 should still be short tier (threshold is >)")
	}

	long := GetEffectiveBillingRates("gpt-5.5", 0, 272001)
	if !long.LongContext {
		t.Fatal("expected long context")
	}
	if long.ModelRatio != 5.0 || long.CachedRatio != 0.5 || long.CompletionRatio != 9.0 {
		t.Fatalf("long rates: %+v", long)
	}
}

func TestParseModelRatioDetail_contextTier(t *testing.T) {
	raw := map[string]interface{}{
		"normal_ratio": 2.5,
		"cached_ratio": 0.25,
		"context_tier": map[string]interface{}{
			"threshold":             float64(272000),
			"normal_multiplier":     float64(2),
			"cached_multiplier":     float64(2),
			"completion_multiplier": float64(1.5),
		},
	}
	d := parseModelRatioDetail(raw)
	if d.ContextTier == nil || d.ContextTier.Threshold != 272000 {
		t.Fatalf("context tier not parsed: %+v", d.ContextTier)
	}
}

func TestGetEffectiveBillingRates_strictModelID(t *testing.T) {
	backup := ModelRatio
	defer func() { ModelRatio = backup }()

	ModelRatio = map[string]ModelRatioDetail{
		"gpt-5.5": {
			NormalRatio: 2.5,
			CachedRatio: 0.25,
			ContextTier: azureOpenAI272KContextTier,
		},
	}
	CompletionRatio = map[string]float64{"gpt-5.5": 6}

	long := GetEffectiveBillingRates("gpt-5.5", 0, 300000)
	if !long.LongContext || long.ModelRatio != 5.0 {
		t.Fatalf("exact model id long tier failed: %+v", long)
	}

	// Wrong case must not silently match configured ratios.
	wrong := GetEffectiveBillingRates("GPT-5.5", 0, 300000)
	if wrong.ModelRatio == 5.0 && wrong.LongContext {
		t.Fatalf("wrong-case model id must not match gpt-5.5 ratios: %+v", wrong)
	}
}

func TestGetCompletionRatio_strictModelID(t *testing.T) {
	backup := CompletionRatio
	defer func() { CompletionRatio = backup }()

	CompletionRatio = map[string]float64{"deepseek-r1": 4}
	if got := GetCompletionRatio("deepseek-r1", 0); got != 4 {
		t.Fatalf("deepseek-r1 completion ratio = %v, want 4", got)
	}
	if got := GetCompletionRatio("DeepSeek-R1", 0); got == 4 {
		t.Fatalf("DeepSeek-R1 must not match deepseek-r1 completion ratio under strict lookup")
	}
}

func TestGetEffectiveBillingRates_wrongCaseV4(t *testing.T) {
	backupMR := ModelRatio
	backupCR := CompletionRatio
	defer func() {
		ModelRatio = backupMR
		CompletionRatio = backupCR
	}()

	ModelRatio = map[string]ModelRatioDetail{
		"DeepSeek-V4-Flash": {NormalRatio: 0.095, CachedRatio: 0.095},
	}
	CompletionRatio = map[string]float64{"DeepSeek-V4-Flash": 2.6842}

	wrong := GetEffectiveBillingRates("Deepseek-V4-Flash", 0, 1000)
	if wrong.ModelRatio < 29.9 {
		t.Fatalf("wrong-case V4 flash must not hit configured ratio: %+v", wrong)
	}
}

func TestCalculateQuota_longContext(t *testing.T) {
	bill := EffectiveBillingRates{
		ModelRatio:      5.0,
		CachedRatio:     0.5,
		CompletionRatio: 9.0,
		LongContext:     true,
	}
	q := CalculateQuota(300000, 4000, 10000, bill, 1.0)
	if q <= 0 {
		t.Fatal("quota should be positive")
	}
	short := EffectiveBillingRates{ModelRatio: 2.5, CachedRatio: 0.25, CompletionRatio: 6}
	qShort := CalculateQuota(50000, 2000, 0, short, 1.0)
	if q <= qShort*2 {
		t.Fatalf("long context quota should be much higher: long=%d short=%d", q, qShort)
	}
}

func TestMergeModelRatioDetail_inheritsDefaultTier(t *testing.T) {
	backup := ModelRatio
	defer func() { ModelRatio = backup }()
	ModelRatio = map[string]ModelRatioDetail{}

	parsed := ModelRatioDetail{NormalRatio: 2.5, CachedRatio: 0.25}
	merged := mergeModelRatioDetail(parsed, "gpt-5.5")
	if merged.ContextTier == nil || merged.ContextTier.Threshold != 272000 {
		t.Fatalf("expected default context tier: %+v", merged.ContextTier)
	}
}

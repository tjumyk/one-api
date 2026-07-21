package openai

import (
	"testing"

	"github.com/songquanpeng/one-api/relay/model"
)

func TestUsageFromResponseStreamUsageReasoningFallback(t *testing.T) {
	u := usageFromResponseStreamUsage(&ResponseStreamUsage{
		InputTokens:  24,
		OutputTokens: 0,
		OutputTokensDetails: struct {
			ReasoningTokens int64 `json:"reasoning_tokens"`
		}{ReasoningTokens: 72},
		TotalTokens: 96,
	})
	if u == nil {
		t.Fatal("expected usage")
	}
	if u.PromptTokens != 24 || u.CompletionTokens != 72 {
		t.Fatalf("unexpected usage: %+v", u)
	}
}

func TestUsageFromResponseStreamUsageCachedTokens(t *testing.T) {
	u := usageFromResponseStreamUsage(&ResponseStreamUsage{
		InputTokens:  1000,
		OutputTokens: 50,
		InputTokensDetails: struct {
			CachedTokens int64 `json:"cached_tokens"`
		}{CachedTokens: 800},
		TotalTokens: 1050,
	})
	if u == nil {
		t.Fatal("expected usage")
	}
	if u.GetCachedTokens() != 800 {
		t.Fatalf("cached tokens = %d, want 800", u.GetCachedTokens())
	}
}

func TestFinalizeResponseUsagePreservesCachedTokens(t *testing.T) {
	u := finalizeResponseUsage(&model.Usage{
		PromptTokens:     1000,
		CompletionTokens: 50,
		TotalTokens:      1050,
	}, "", "gpt-5.5", 0)
	u.SetCachedTokens(800)
	out := finalizeResponseUsage(u, "hello", "gpt-5.5", 0)
	if out.GetCachedTokens() != 800 {
		t.Fatalf("cached lost after finalize: %d", out.GetCachedTokens())
	}
}

func TestFinalizeResponseUsageFillsCompletionFromText(t *testing.T) {
	u := finalizeResponseUsage(&model.Usage{
		PromptTokens:     13,
		CompletionTokens: 0,
		TotalTokens:      13,
	}, "billing-ok:gpt-5", "gpt-5", 13)
	if u.CompletionTokens == 0 {
		t.Fatalf("expected completion from text, got %+v", u)
	}
	if u.TotalTokens < u.PromptTokens+u.CompletionTokens {
		t.Fatalf("total too small: %+v", u)
	}
}

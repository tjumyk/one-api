package controller

import "testing"

func TestValidateChannelModelID_exactCatalog(t *testing.T) {
	models := "DeepSeek-V4-Pro,DeepSeek-V4-Flash,deepseek-reasoner"
	mapping := map[string]string{
		"deepseek-reasoner": "DeepSeek-R1",
	}

	if err := validateChannelModelID("DeepSeek-V4-Flash", "DeepSeek-V4-Flash", models, mapping); err != nil {
		t.Fatalf("valid flash id rejected: %v", err)
	}
	if err := validateChannelModelID("deepseek-reasoner", "DeepSeek-R1", models, mapping); err != nil {
		t.Fatalf("mapped alias rejected: %v", err)
	}
	if err := validateChannelModelID("Deepseek-V4-Flash", "Deepseek-V4-Flash", models, mapping); err == nil {
		t.Fatal("wrong-case model id must be rejected")
	}
	if err := validateChannelModelID("deepseek-v4-pro", "deepseek-v4-pro", models, mapping); err == nil {
		t.Fatal("lowercase pro id must be rejected")
	}
}

func TestValidateChannelModelID_mappingTarget(t *testing.T) {
	models := "gpt-3.5-turbo,gpt-4"
	mapping := map[string]string{"gpt-3.5-turbo": "gpt-35-turbo"}
	if err := validateChannelModelID("gpt-3.5-turbo", "gpt-35-turbo", models, mapping); err != nil {
		t.Fatalf("azure mapping rejected: %v", err)
	}
}

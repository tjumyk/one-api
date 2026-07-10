package openai

import (
	"fmt"
	"github.com/songquanpeng/one-api/relay/channeltype"
	"github.com/songquanpeng/one-api/relay/model"
	"strings"
)

func ResponseText2Usage(responseText string, modeName string, promptTokens int) *model.Usage {
	usage := &model.Usage{}
	usage.PromptTokens = promptTokens
	usage.CompletionTokens = CountTokenText(responseText, modeName)
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	return usage
}

// finalizeStreamUsage keeps upstream usage when present and only estimates missing fields.
func finalizeStreamUsage(usage *model.Usage, responseText string, modelName string, promptTokens int) *model.Usage {
	if usage == nil {
		usage = &model.Usage{}
	}
	cached := usage.GetCachedTokens()
	if usage.PromptTokens == 0 && promptTokens > 0 {
		usage.PromptTokens = promptTokens
	}
	if usage.CompletionTokens == 0 && responseText != "" {
		usage.CompletionTokens = CountTokenText(responseText, modelName)
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	} else if usage.TotalTokens < usage.PromptTokens+usage.CompletionTokens {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	if cached > 0 {
		usage.SetCachedTokens(cached)
	}
	return usage
}

func GetFullRequestURL(baseURL string, requestURL string, channelType int) string {
	fullRequestURL := fmt.Sprintf("%s%s", baseURL, requestURL)

	if strings.HasPrefix(baseURL, "https://gateway.ai.cloudflare.com") {
		switch channelType {
		case channeltype.OpenAI:
			fullRequestURL = fmt.Sprintf("%s%s", baseURL, strings.TrimPrefix(requestURL, "/v1"))
		case channeltype.Azure:
			fullRequestURL = fmt.Sprintf("%s%s", baseURL, strings.TrimPrefix(requestURL, "/openai/deployments"))
		}
	} else if strings.Contains(baseURL, "services.ai.azure.com") {
		fullRequestURL = fmt.Sprintf("%s%s", baseURL, strings.TrimPrefix(requestURL, "/v1"))
	}
	return fullRequestURL
}

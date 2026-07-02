package controller

import (
	"encoding/json"
	"fmt"
)

// prepareResponsesRequestBody forwards the client's original Responses JSON while applying
// proxy-side edits only: remove stream_options (Azure rejects it) and optional model mapping.
func prepareResponsesRequestBody(raw []byte, originModel, actualModel string) ([]byte, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("invalid responses json: %w", err)
	}
	delete(body, "stream_options")
	if actualModel != "" && originModel != "" && actualModel != originModel {
		body["model"] = actualModel
	}
	out, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal responses body: %w", err)
	}
	return out, nil
}

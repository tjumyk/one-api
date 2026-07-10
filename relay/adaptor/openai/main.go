package openai

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/songquanpeng/one-api/common/render"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/conv"
	"github.com/songquanpeng/one-api/common/logger"
	"github.com/songquanpeng/one-api/relay/model"
	"github.com/songquanpeng/one-api/relay/relaymode"
)

const (
	dataPrefix       = "data: "
	done             = "[DONE]"
	dataPrefixLength = len(dataPrefix)
	// Azure Responses SSE (e.g. response.completed) can exceed the default 64KB scanner limit.
	maxSSELineSize = 8 * 1024 * 1024
)

func newSSEScanner(r io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), maxSSELineSize)
	scanner.Split(bufio.ScanLines)
	return scanner
}

func StreamHandler(c *gin.Context, resp *http.Response, relayMode int) (*model.ErrorWithStatusCode, string, *model.Usage) {
	responseText := ""
	scanner := newSSEScanner(resp.Body)
	var usage *model.Usage

	common.SetEventStreamHeaders(c)

	doneRendered := false
	for scanner.Scan() {
		data := scanner.Text()
		if len(data) < dataPrefixLength { // ignore blank line or wrong format
			continue
		}
		if data[:dataPrefixLength] != dataPrefix && data[:dataPrefixLength] != done {
			continue
		}
		if strings.HasPrefix(data[dataPrefixLength:], done) {
			render.StringData(c, data)
			doneRendered = true
			continue
		}
		switch relayMode {
		case relaymode.ChatCompletions:
			var streamResponse ChatCompletionsStreamResponse
			err := json.Unmarshal([]byte(data[dataPrefixLength:]), &streamResponse)
			if err != nil {
				logger.SysError("error unmarshalling stream response: " + err.Error())
				render.StringData(c, data) // if error happened, pass the data to client
				continue                   // just ignore the error
			}
			if len(streamResponse.Choices) == 0 && streamResponse.Usage == nil {
				// but for empty choice and no usage, we should not pass it to client, this is for azure
				continue // just ignore empty choice
			}
			render.StringData(c, data)
			for _, choice := range streamResponse.Choices {
				responseText += conv.AsString(choice.Delta.Content)
			}
			if streamResponse.Usage != nil {
				usage = streamResponse.Usage
			}
		case relaymode.Completions:
			render.StringData(c, data)
			var streamResponse CompletionsStreamResponse
			err := json.Unmarshal([]byte(data[dataPrefixLength:]), &streamResponse)
			if err != nil {
				logger.SysError("error unmarshalling stream response: " + err.Error())
				continue
			}
			for _, choice := range streamResponse.Choices {
				responseText += choice.Text
			}
		case relaymode.Response:
			render.StringData(c, data)
			var streamResponse ResponseStreamResponse
			err := json.Unmarshal([]byte(data[dataPrefixLength:]), &streamResponse)
			if err != nil {
				logger.SysError("error unmarshalling stream response: " + err.Error())
				continue
			}
			applyResponseStreamEvent(&streamResponse, &responseText, &usage)

		}
	}

	if err := scanner.Err(); err != nil {
		logger.SysError("error reading stream: " + err.Error())
	}

	if !doneRendered {
		render.Done(c)
	}

	err := resp.Body.Close()
	if err != nil {
		return ErrorWrapper(err, "close_response_body_failed", http.StatusInternalServerError), "", nil
	}

	return nil, responseText, usage
}

func getResponseOutputText(response *ResponseTextResponse) string {
	chunks := make([]string, 0)
	for _, output := range response.Output {
		for _, content := range output.Content {
			if content.Type == "output_text" || content.Type == "text" {
				chunks = append(chunks, content.Text)
			}
		}
	}
	return strings.Join(chunks, "")
}

func getResponseStreamOutputText(outputs []ResponseStreamOutput) string {
	chunks := make([]string, 0)
	for _, output := range outputs {
		if output.Content == nil {
			continue
		}
		for _, content := range *output.Content {
			if content.Type == "output_text" || content.Type == "text" {
				chunks = append(chunks, content.Text)
			}
		}
	}
	return strings.Join(chunks, "")
}

func usageFromResponseStreamUsage(streamUsage *ResponseStreamUsage) *model.Usage {
	if streamUsage == nil {
		return nil
	}
	if streamUsage.InputTokens == 0 && streamUsage.OutputTokens == 0 && streamUsage.TotalTokens == 0 {
		return nil
	}
	completionTokens := int(streamUsage.OutputTokens)
	if completionTokens == 0 && streamUsage.OutputTokensDetails.ReasoningTokens > 0 {
		completionTokens = int(streamUsage.OutputTokensDetails.ReasoningTokens)
	}
	usage := &model.Usage{
		PromptTokens:     int(streamUsage.InputTokens),
		CompletionTokens: completionTokens,
		TotalTokens:      int(streamUsage.TotalTokens),
	}
	if streamUsage.InputTokensDetails.CachedTokens != 0 {
		usage.SetCachedTokens(int(streamUsage.InputTokensDetails.CachedTokens))
	}
	if usage.TotalTokens < usage.PromptTokens+usage.CompletionTokens {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	return usage
}

func finalizeResponseUsage(usage *model.Usage, responseText string, modelName string, promptTokens int) *model.Usage {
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

func applyResponseStreamEvent(streamResponse *ResponseStreamResponse, responseText *string, usage **model.Usage) {
	switch streamResponse.Type {
	case "response.output_text.delta":
		*responseText += streamResponse.Delta
	case "response.output_text.done":
		if streamResponse.Text != "" {
			*responseText += streamResponse.Text
		}
	case "response.output_item.done":
		if streamResponse.Item != nil {
			if text := getResponseStreamOutputText([]ResponseStreamOutput{*streamResponse.Item}); text != "" {
				*responseText += text
			}
		}
	case "response.completed", "response.incomplete":
		if streamResponse.Text != "" {
			*responseText = streamResponse.Text
		}
		if streamResponse.Response != nil {
			if text := getResponseStreamOutputText(streamResponse.Response.Output); text != "" && *responseText == "" {
				*responseText = text
			}
			if u := usageFromResponseStreamUsage(&streamResponse.Response.Usage); u != nil {
				*usage = u
			}
		}
		if *usage == nil {
			*usage = usageFromResponseStreamUsage(streamResponse.Usage)
		}
	}
}

func ResponseHandler(c *gin.Context, resp *http.Response, promptTokens int, modelName string) (*model.ErrorWithStatusCode, *model.Usage) {
	var response ResponseTextResponse
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return ErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError), nil
	}
	err = resp.Body.Close()
	if err != nil {
		return ErrorWrapper(err, "close_response_body_failed", http.StatusInternalServerError), nil
	}
	if len(responseBody) == 0 {
		resp.Body = io.NopCloser(bytes.NewBuffer(responseBody))
		for k, v := range resp.Header {
			c.Writer.Header().Set(k, v[0])
		}
		c.Writer.WriteHeader(resp.StatusCode)
		c.Render(-1, common.CustomEvent{Data: ""})
		c.Writer.Flush()
		return nil, &model.Usage{PromptTokens: 0, CompletionTokens: 0, TotalTokens: 0}
	}
	if err = json.Unmarshal(responseBody, &response); err != nil {
		return ErrorWrapper(err, "unmarshal_response_body_failed", http.StatusInternalServerError), nil
	}
	if response.Error != nil && response.Error.Message != "" {
		return &model.ErrorWithStatusCode{Error: *response.Error, StatusCode: resp.StatusCode}, nil
	}

	resp.Body = io.NopCloser(bytes.NewBuffer(responseBody))
	for k, v := range resp.Header {
		c.Writer.Header().Set(k, v[0])
	}
	c.Writer.WriteHeader(resp.StatusCode)
	_, err = io.Copy(c.Writer, resp.Body)
	if err != nil {
		return ErrorWrapper(err, "copy_response_body_failed", http.StatusInternalServerError), nil
	}
	err = resp.Body.Close()
	if err != nil {
		return ErrorWrapper(err, "close_response_body_failed", http.StatusInternalServerError), nil
	}

	usage := usageFromResponseStreamUsage(&response.Usage)
	if usage == nil {
		usage = &model.Usage{}
	}
	responseText := getResponseOutputText(&response)
	return nil, finalizeResponseUsage(usage, responseText, modelName, promptTokens)
}

func Handler(c *gin.Context, resp *http.Response, promptTokens int, modelName string) (*model.ErrorWithStatusCode, *model.Usage) {
	var textResponse SlimTextResponse
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return ErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError), nil
	}
	err = resp.Body.Close()
	if err != nil {
		return ErrorWrapper(err, "close_response_body_failed", http.StatusInternalServerError), nil
	}
	if len(responseBody) == 0 { // in case response body is empty (e.g. deepseek under high pressure)
		resp.Body = io.NopCloser(bytes.NewBuffer(responseBody))
		for k, v := range resp.Header {
			c.Writer.Header().Set(k, v[0])
		}
		c.Writer.WriteHeader(resp.StatusCode)

		//c.Writer.Write([]byte("{}"))
		c.Render(-1, common.CustomEvent{Data: ""})
		c.Writer.Flush()
		err = resp.Body.Close()
		if err != nil {
			return ErrorWrapper(err, "close_response_body_failed", http.StatusInternalServerError), nil
		}

		return nil, &model.Usage{ // assume no actual usage in this case
			PromptTokens:     0,
			CompletionTokens: 0,
			TotalTokens:      0,
		}
	}
	err = json.Unmarshal(responseBody, &textResponse)
	if err != nil {
		return ErrorWrapper(err, "unmarshal_response_body_failed", http.StatusInternalServerError), nil
	}
	if textResponse.Error.Type != "" {
		return &model.ErrorWithStatusCode{
			Error:      textResponse.Error,
			StatusCode: resp.StatusCode,
		}, nil
	}
	// Reset response body
	resp.Body = io.NopCloser(bytes.NewBuffer(responseBody))

	// We shouldn't set the header before we parse the response body, because the parse part may fail.
	// And then we will have to send an error response, but in this case, the header has already been set.
	// So the HTTPClient will be confused by the response.
	// For example, Postman will report error, and we cannot check the response at all.
	for k, v := range resp.Header {
		c.Writer.Header().Set(k, v[0])
	}
	c.Writer.WriteHeader(resp.StatusCode)
	_, err = io.Copy(c.Writer, resp.Body)
	if err != nil {
		return ErrorWrapper(err, "copy_response_body_failed", http.StatusInternalServerError), nil
	}
	err = resp.Body.Close()
	if err != nil {
		return ErrorWrapper(err, "close_response_body_failed", http.StatusInternalServerError), nil
	}

	if textResponse.Usage.TotalTokens == 0 || (textResponse.Usage.PromptTokens == 0 && textResponse.Usage.CompletionTokens == 0) {
		completionTokens := 0
		for _, choice := range textResponse.Choices {
			completionTokens += CountTokenText(choice.Message.StringContent(), modelName)
		}
		textResponse.Usage = model.Usage{
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
			TotalTokens:      promptTokens + completionTokens,
		}
	}
	return nil, &textResponse.Usage
}

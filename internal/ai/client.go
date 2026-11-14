package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// StreamFunc receives assistant content deltas.
type StreamFunc func(string)

// Message is one OpenAI chat message.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is a function the model asks the app to run.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// FunctionCall names a tool and carries its JSON arguments.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool is a function exposed to the model.
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction describes a callable tool.
type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Client calls an OpenAI-compatible chat completions endpoint.
type Client struct {
	APIKey  string
	BaseURL string
	Model   string
	HTTP    *http.Client
}

type response struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Complete asks for the next assistant message.
func (c *Client) Complete(ctx context.Context, messages []Message, tools []Tool) (Message, error) {
	return c.request(ctx, messages, tools, false, nil)
}

// Stream asks for the next assistant message, calling onDelta as content
// arrives.
func (c *Client) Stream(ctx context.Context, messages []Message, tools []Tool, onDelta StreamFunc) (Message, error) {
	return c.request(ctx, messages, tools, true, onDelta)
}

func (c *Client) request(ctx context.Context, messages []Message, tools []Tool, stream bool, onDelta StreamFunc) (Message, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return Message{}, fmt.Errorf("AI API key is required")
	}
	model := strings.TrimSpace(c.Model)
	if model == "" {
		model = "gpt-4.1-mini"
	}
	payload := map[string]any{"model": model, "messages": messages}
	if stream {
		payload["stream"] = true
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = "auto"
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Message{}, err
	}
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Message{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return Message{}, err
	}
	defer resp.Body.Close()
	if stream && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return c.readStream(resp.Body, onDelta)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Message{}, err
	}
	var out response
	if err := json.Unmarshal(data, &out); err != nil {
		return Message{}, fmt.Errorf("AI response: %w", err)
	}
	if out.Error != nil {
		return Message{}, fmt.Errorf("AI API: %s", out.Error.Message)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Message{}, fmt.Errorf("AI API: %s", resp.Status)
	}
	if len(out.Choices) == 0 {
		return Message{}, fmt.Errorf("AI returned no choices")
	}
	return out.Choices[0].Message, nil
}

func (c *Client) readStream(body io.Reader, onDelta StreamFunc) (Message, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64<<10), 2<<20)
	message := Message{Role: "assistant"}
	calls := map[int]*ToolCall{}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return Message{}, fmt.Errorf("AI API: %s", chunk.Error.Message)
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			message.Content += delta.Content
			if onDelta != nil {
				onDelta(delta.Content)
			}
		}
		for _, part := range delta.ToolCalls {
			call := calls[part.Index]
			if call == nil {
				call = &ToolCall{Type: part.Type}
				calls[part.Index] = call
			}
			if part.ID != "" {
				call.ID = part.ID
			}
			call.Function.Name += part.Function.Name
			call.Function.Arguments += part.Function.Arguments
		}
	}
	if err := scanner.Err(); err != nil {
		return Message{}, err
	}
	indexes := make([]int, 0, len(calls))
	for index := range calls {
		indexes = append(indexes, index)
	}
	for i := 0; i < len(indexes); i++ {
		for j := i + 1; j < len(indexes); j++ {
			if indexes[j] < indexes[i] {
				indexes[i], indexes[j] = indexes[j], indexes[i]
			}
		}
	}
	for _, index := range indexes {
		message.ToolCalls = append(message.ToolCalls, *calls[index])
	}
	return message, nil
}

// ParseArguments decodes a tool call's JSON object.
func ParseArguments(call ToolCall) (map[string]any, error) {
	var args map[string]any
	if strings.TrimSpace(call.Function.Arguments) == "" {
		return map[string]any{}, nil
	}
	if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
		return nil, err
	}
	return args, nil
}

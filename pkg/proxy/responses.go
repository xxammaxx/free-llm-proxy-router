package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (s *Server) handleResponses(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method_not_allowed", "method not allowed")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	var request map[string]any
	if err != nil || json.Unmarshal(data, &request) != nil || request == nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "invalid_json", "invalid Responses request")
		return
	}
	toolNames := make(map[string]responseToolName)
	chat, err := responsesToChat(request, toolNames)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "unsupported_responses_request", err.Error())
		return
	}
	body, err := json.Marshal(chat)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "invalid_body", "invalid Responses input")
		return
	}
	next := r.Clone(r.Context())
	next.Body = io.NopCloser(bytes.NewReader(body))
	next.ContentLength = int64(len(body))
	stream, _ := request["stream"].(bool)
	reply := &responsesWriter{w: w, stream: stream, id: "resp_" + newTraceID(),
		model: chat["model"].(string), message: -1, calls: make(map[int]int),
		arguments: make(map[int]*strings.Builder), output: []map[string]any{}, toolNames: toolNames}
	s.handleChatCompletions(reply, next)
	reply.finish()
}

// Translate stateless text and client-executed functions. Unsupported hosted
// features are rejected before reaching the inference path.
func responsesToChat(request map[string]any, names map[string]responseToolName) (map[string]any, error) {
	for _, key := range []string{"previous_response_id", "conversation", "background", "store",
		"truncation", "prompt"} {
		value := request[key]
		if value != nil && value != false {
			return nil, fmt.Errorf("%s is unsupported by this stateless adapter", key)
		}
	}
	if include, exists := request["include"]; exists && include != nil {
		fields, ok := include.([]any)
		if !ok {
			return nil, fmt.Errorf("include must be an array")
		}
		for _, field := range fields {
			// The adapter never creates reasoning items. Codex may still
			// request encryption for reasoning items if any are emitted.
			if field != "reasoning.encrypted_content" {
				return nil, fmt.Errorf("additional response fields are unsupported")
			}
		}
	}
	if rawText := request["text"]; rawText != nil {
		text, _ := rawText.(map[string]any)
		format, _ := text["format"].(map[string]any)
		if len(text) != 1 || len(format) != 1 || format["type"] != "text" {
			return nil, fmt.Errorf("only plain-text output is supported")
		}
	}
	if choice := request["tool_choice"]; choice != nil && choice != "auto" && choice != "none" && choice != "required" {
		return nil, fmt.Errorf("unsupported tool_choice")
	}
	model, _ := request["model"].(string)
	if model == "" {
		return nil, fmt.Errorf("model is required")
	}
	messages := []map[string]any{}
	if instructions, _ := request["instructions"].(string); instructions != "" {
		messages = append(messages, map[string]any{"role": "system", "content": instructions})
	}
	switch input := request["input"].(type) {
	case string:
		messages = append(messages, map[string]any{"role": "user", "content": input})
	case []any:
		var err error
		messages, err = responsesMessages(input, messages)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("input must be a string or an array of supported items")
	}

	chat := map[string]any{"model": model, "messages": messages, "stream": request["stream"]}
	for _, key := range []string{"parallel_tool_calls", "temperature", "top_p", "tool_choice"} {
		if value, ok := request[key]; ok {
			chat[key] = value
		}
	}
	if value, ok := request["max_output_tokens"]; ok {
		chat["max_tokens"] = value
	}
	if reasoning, ok := request["reasoning"].(map[string]any); ok {
		chat["reasoning_effort"] = reasoning["effort"]
	}
	if tools, ok := request["tools"].([]any); ok {
		converted, err := responsesTools(tools, names)
		if err != nil {
			return nil, err
		}
		chat["tools"] = converted
	} else if request["tools"] != nil {
		return nil, fmt.Errorf("tools must be an array")
	}
	return chat, nil
}

type responseToolName struct {
	namespace string
	name      string
}

func (n responseToolName) upstream() string {
	if n.namespace != "" {
		return n.namespace + "__" + n.name
	}
	return n.name
}

func responsesTools(tools []any, names map[string]responseToolName) ([]map[string]any, error) {
	out := []map[string]any{}
	appendTool := func(tool map[string]any, namespace string) error {
		name, _ := tool["name"].(string)
		if tool["type"] != "function" || name == "" || tool["defer_loading"] == true {
			return fmt.Errorf("only client function tools are supported")
		}
		ref := responseToolName{namespace: namespace, name: name}
		key := ref.upstream()
		if _, exists := names[key]; exists || len(key) > 64 {
			return fmt.Errorf("function names must be distinct and at most 64 characters after namespace conversion")
		}
		names[key] = ref
		fn := map[string]any{"name": key}
		for _, k := range []string{"description", "parameters", "strict"} {
			if value, ok := tool[k]; ok {
				fn[k] = value
			}
		}
		out = append(out, map[string]any{"type": "function", "function": fn})
		return nil
	}
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		if tool["type"] != "namespace" {
			if err := appendTool(tool, ""); err != nil {
				return nil, err
			}
			continue
		}
		namespace, _ := tool["name"].(string)
		members, _ := tool["tools"].([]any)
		if namespace == "" || len(members) == 0 {
			return nil, fmt.Errorf("namespace requires a name and function tools")
		}
		for _, rawMember := range members {
			member, _ := rawMember.(map[string]any)
			if err := appendTool(member, namespace); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func responsesMessages(input []any, messages []map[string]any) ([]map[string]any, error) {
	for _, raw := range input {
		item, _ := raw.(map[string]any)
		switch kind, _ := item["type"].(string); kind {
		case "", "message":
			role, _ := item["role"].(string)
			switch role {
			case "system", "user", "assistant":
			case "developer":
				role = "system"
			default:
				return nil, fmt.Errorf("unsupported message role")
			}
			content, ok := responsesInputText(item["content"])
			if !ok {
				return nil, fmt.Errorf("only text message content is supported")
			}
			messages = append(messages, map[string]any{"role": role, "content": content})
		case "function_call":
			id, idOK := item["call_id"].(string)
			name, nameOK := item["name"].(string)
			args, argsOK := item["arguments"].(string)
			if !idOK || id == "" || !nameOK || name == "" || !argsOK {
				return nil, fmt.Errorf("function calls require call_id, name and arguments")
			}
			namespace, _ := item["namespace"].(string)
			ref := responseToolName{namespace: namespace, name: name}
			call := map[string]any{"id": id, "type": "function",
				"function": map[string]any{"name": ref.upstream(), "arguments": args}}
			if n := len(messages); n > 0 && messages[n-1]["role"] == "assistant" {
				calls, _ := messages[n-1]["tool_calls"].([]map[string]any)
				messages[n-1]["tool_calls"] = append(calls, call)
			} else {
				messages = append(messages, map[string]any{"role": "assistant", "tool_calls": []map[string]any{call}})
			}
		case "function_call_output":
			id, idOK := item["call_id"].(string)
			output, ok := responsesInputText(item["output"])
			if !ok || !idOK || id == "" {
				return nil, fmt.Errorf("function output requires call_id and text")
			}
			messages = append(messages, map[string]any{"role": "tool", "tool_call_id": id, "content": output})
		default:
			return nil, fmt.Errorf("unsupported input item type")
		}
	}
	return messages, nil
}

func responsesInputText(value any) (string, bool) {
	switch content := value.(type) {
	case string:
		return content, true
	case []any:
		var b strings.Builder
		for _, raw := range content {
			part, _ := raw.(map[string]any)
			text, ok := part["text"].(string)
			if !ok || (part["type"] != "input_text" && part["type"] != "output_text") {
				return "", false
			}
			b.WriteString(text)
		}
		return b.String(), true
	}
	return "", false
}

type responsesWriter struct {
	w                   http.ResponseWriter
	stream              bool
	status              int
	model, id, finishAt string
	pending             bytes.Buffer
	eventPayload        bytes.Buffer
	content             strings.Builder
	arguments           map[int]*strings.Builder
	output              []map[string]any
	message             int
	calls               map[int]int
	toolNames           map[string]responseToolName
	usage               *completionUsage
	sequence            int
	createdAt           int64
	failed              bool
	totalBytes          int64
}

func (r *responsesWriter) Header() http.Header { return r.w.Header() }

func (r *responsesWriter) WriteHeader(status int) {
	r.status = status
	if status != http.StatusOK {
		r.w.WriteHeader(status)
		return
	}
	r.createdAt = time.Now().Unix()
	if model := r.Header().Get("X-Used-Model"); model != "" {
		r.model = model
	}
	r.Header().Del("Content-Length")
	if r.stream {
		r.Header().Set("Content-Type", "text/event-stream")
		r.w.WriteHeader(status)
		r.event("response.created", map[string]any{"response": r.response("in_progress")})
	}
}

func (r *responsesWriter) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.WriteHeader(http.StatusOK)
	}
	if r.status != http.StatusOK {
		return r.w.Write(data)
	}
	r.totalBytes += int64(len(data))
	if r.totalBytes > maxResponseBytes {
		r.failed = true
		return 0, fmt.Errorf("Responses conversion exceeded the size limit")
	}
	r.pending.Write(data)
	if r.stream {
		for {
			line, _, found := bytes.Cut(r.pending.Bytes(), []byte{'\n'})
			if !found {
				break
			}
			line = bytes.TrimSuffix(line, []byte{'\r'})
			if payload, found := bytes.CutPrefix(line, []byte("data:")); found {
				r.eventPayload.Write(bytes.TrimPrefix(payload, []byte(" ")))
				r.eventPayload.WriteByte('\n')
			}
			if len(line) == 0 && r.eventPayload.Len() != 0 {
				payload := bytes.TrimSpace(r.eventPayload.Bytes())
				if !bytes.Equal(payload, []byte("[DONE]")) {
					r.convert(payload)
				}
				r.eventPayload.Reset()
			}
			r.pending.Next(len(line) + 1)
		}
	}
	return len(data), nil
}

func (r *responsesWriter) Flush() {
	if f, ok := r.w.(http.Flusher); r.stream && ok {
		f.Flush()
	}
}

func (r *responsesWriter) event(kind string, data map[string]any) {
	if !r.stream {
		return
	}
	data["type"] = kind
	data["sequence_number"] = r.sequence
	r.sequence++
	encoded, err := json.Marshal(data)
	if err != nil {
		r.failed = true
		return
	}
	if _, err := fmt.Fprintf(r.w, "event: %s\ndata: %s\n\n", kind, encoded); err != nil {
		r.failed = true
	}
	r.Flush()
}

func (r *responsesWriter) response(status string) map[string]any {
	var usage any
	if r.usage != nil {
		total := r.usage.TotalTokens
		if total == 0 {
			total = r.usage.PromptTokens + r.usage.CompletionTokens
		}
		usage = map[string]int{"input_tokens": r.usage.PromptTokens, "output_tokens": r.usage.CompletionTokens, "total_tokens": total}
	}
	return map[string]any{"id": r.id, "object": "response", "model": r.model,
		"created_at": r.createdAt, "status": status, "output": r.output, "usage": usage}
}

type responsesChatDelta struct {
	Content   string `json:"content"`
	ToolCalls []struct {
		Index    *int   `json:"index"`
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func (r *responsesWriter) convert(data []byte) {
	var chunk struct {
		Choices []struct {
			Delta   responsesChatDelta `json:"delta"`
			Message responsesChatDelta `json:"message"`
			Finish  string             `json:"finish_reason"`
		} `json:"choices"`
		Usage *completionUsage `json:"usage"`
		Error any              `json:"error"`
	}
	if json.Unmarshal(data, &chunk) != nil || chunk.Error != nil {
		r.failed = true
		return
	}
	if chunk.Usage != nil {
		r.usage = chunk.Usage
	}
	if len(chunk.Choices) == 0 {
		return
	}
	choice := chunk.Choices[0]
	delta := choice.Delta
	if !r.stream {
		delta = choice.Message
	}
	if delta.Content != "" {
		r.addText(delta.Content)
	}
	for i, tool := range delta.ToolCalls {
		if tool.Index != nil {
			i = *tool.Index
		}
		r.addTool(i, tool.ID, tool.Function.Name, tool.Function.Arguments)
	}
	if choice.Finish != "" {
		r.finishAt = choice.Finish
	}
}

func (r *responsesWriter) addText(text string) {
	if r.message < 0 {
		r.message = len(r.output)
		part := map[string]any{"type": "output_text", "text": "", "annotations": []any{}}
		item := map[string]any{"id": "msg_" + newTraceID(), "type": "message", "role": "assistant",
			"status": "in_progress", "content": []map[string]any{part}}
		r.output = append(r.output, item)
		r.event("response.output_item.added", map[string]any{"output_index": r.message, "item": item})
		r.event("response.content_part.added", map[string]any{"output_index": r.message,
			"item_id": item["id"], "content_index": 0, "part": part})
	}
	item := r.output[r.message]
	r.content.WriteString(text)
	r.event("response.output_text.delta", map[string]any{"output_index": r.message,
		"item_id": item["id"], "content_index": 0, "delta": text})
}

func (r *responsesWriter) addTool(index int, id, name, args string) {
	outputIndex, exists := r.calls[index]
	if !exists {
		if id == "" || name == "" {
			r.failed = true
			return
		}
		outputIndex = len(r.output)
		r.calls[index] = outputIndex
		r.arguments[outputIndex] = &strings.Builder{}
		item := map[string]any{"id": "fc_" + newTraceID(), "type": "function_call", "name": name,
			"call_id": id, "arguments": "", "status": "in_progress"}
		if tool, ok := r.toolNames[name]; ok && tool.namespace != "" {
			item["name"] = tool.name
			item["namespace"] = tool.namespace
		}
		r.output = append(r.output, item)
		r.event("response.output_item.added", map[string]any{"output_index": outputIndex, "item": item})
	}
	if args != "" {
		item := r.output[outputIndex]
		r.arguments[outputIndex].WriteString(args)
		r.event("response.function_call_arguments.delta",
			map[string]any{"output_index": outputIndex, "item_id": item["id"], "delta": args})
	}
}

func (r *responsesWriter) finish() {
	if r.status != http.StatusOK {
		return
	}
	if !r.stream {
		r.convert(r.pending.Bytes())
	}
	if r.failed || r.finishAt == "" {
		if r.stream {
			r.event("error", map[string]any{"code": "upstream_error", "message": "upstream response interrupted"})
		} else {
			writeError(r.w, http.StatusBadGateway, "server_error", "upstream_error", "invalid upstream completion")
		}
		return
	}
	status, event := "completed", "response.completed"
	var incomplete any
	if r.finishAt == "length" || r.finishAt == "content_filter" {
		status, event = "incomplete", "response.incomplete"
		reason := "max_output_tokens"
		if r.finishAt == "content_filter" {
			reason = "content_filter"
		}
		incomplete = map[string]string{"reason": reason}
	}
	for index, item := range r.output {
		item["status"] = status
		if index == r.message {
			part := item["content"].([]map[string]any)[0]
			part["text"] = r.content.String()
			r.event("response.output_text.done", map[string]any{"output_index": index,
				"item_id": item["id"], "content_index": 0, "text": part["text"]})
			r.event("response.content_part.done", map[string]any{"output_index": index,
				"item_id": item["id"], "content_index": 0, "part": part})
		} else {
			item["arguments"] = r.arguments[index].String()
			r.event("response.function_call_arguments.done", map[string]any{"output_index": index,
				"item_id": item["id"], "name": item["name"], "arguments": item["arguments"]})
		}
		r.event("response.output_item.done", map[string]any{"output_index": index, "item": item})
	}
	result := r.response(status)
	result["incomplete_details"] = incomplete
	if r.stream {
		r.event(event, map[string]any{"response": result})
	} else {
		writeJSON(r.w, http.StatusOK, result)
	}
}

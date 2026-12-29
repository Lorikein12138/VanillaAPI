package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
)

func workbenchTextBody(protocol, model string, in WorkbenchCreate) map[string]any {
	body := map[string]any{"model": model}
	messages := make([]map[string]string, 0, len(in.Messages)+1)
	for _, m := range in.Messages {
		messages = append(messages, map[string]string{"role": m.Role, "content": m.Text})
	}
	messages = append(messages, map[string]string{"role": "user", "content": in.Prompt})
	body["stream"] = true
	switch protocol {
	case "responses":
		body["input"], body["max_output_tokens"], body["store"] = messages, in.number("max_tokens"), false
	case "messages":
		body["messages"], body["max_tokens"], body["temperature"] = messages, in.number("max_tokens"), in.Parameters["temperature"]
	case "chat":
		body["messages"], body["max_tokens"] = messages, in.number("max_tokens")
		body["stream_options"] = map[string]bool{"include_usage": true}
	}
	return body
}

// These are local gateway paths. The regular scheduler selects an eligible
// account and its configured upstream protocol, credentials and model mapping.
func workbenchRequest(ctx context.Context, e *WorkbenchExecution, files []WorkbenchFile) (*http.Request, error) {
	if e.Status == "processing" {
		path := map[string]string{"compatible_video": "/v1/tasks/", "ark_video": "/api/v3/contents/generations/tasks/",
			"ark_audio": "/api/v3/contents/generations/tasks/", "grok_video": "/v1/videos/generations/"}[e.Protocol]
		if path == "" || !isSafeUpstreamPathSegment(e.UpstreamID) {
			return nil, ErrWorkbenchInvalid
		}
		return workbenchHTTP(ctx, http.MethodGet, path+e.UpstreamID, "", nil)
	}
	in := e.Input
	if len(in.Assets) != len(files) {
		return nil, ErrWorkbenchInvalid
	}
	for i, f := range files {
		if in.Assets[i].ID != f.ID || len(f.Content) == 0 {
			return nil, ErrWorkbenchInvalid
		}
	}
	var path string
	body := map[string]any{"model": e.Model}
	switch e.Protocol {
	case "responses", "messages", "chat":
		body = workbenchTextBody(e.Protocol, e.Model, in)
		path = map[string]string{"responses": "/v1/responses", "messages": "/v1/messages", "chat": "/v1/chat/completions"}[e.Protocol]
	case "gemini", "gemini_image":
		if !isSafeUpstreamPathSegment(e.Model) {
			return nil, ErrWorkbenchOption
		}
		path = "/v1beta/models/" + e.Model + ":generateContent"
		body = workbenchGemini(e, files)
	case "images", "grok_image":
		path = "/v1/images/generations"
		if e.Operation == "edit" {
			if len(files) == 0 {
				return nil, ErrWorkbenchInvalid
			}
			path = "/v1/images/edits"
			if e.Protocol == "images" {
				return workbenchMultipart(ctx, e, path, files)
			}
			body["image"] = grokMediaImageObject(workbenchDataURI(files[0]))
		}
		body["prompt"], body["n"] = in.Prompt, 1
		if e.Protocol == "images" {
			for k, v := range workbenchImageParams(in) {
				body[k] = v
			}
		} else {
			if size := in.option("size"); size != "" {
				body["size"] = size
			}
			body["aspect_ratio"], body["response_format"] = in.option("aspect_ratio"), "b64_json"
		}
	case "tts":
		path = "/v1/tts"
		language := in.option("language")
		if language == "" {
			language = "zh"
		}
		body = map[string]any{"text": in.Prompt, "language": language, "voice_id": in.option("voice")}
		if speed, ok := in.Parameters["speed"]; ok {
			body["speed"] = speed
		}
		if codec := in.option("output_format"); codec != "" {
			sampleRate, _ := strconv.Atoi(in.option("sample_rate"))
			format := map[string]any{"codec": codec, "sample_rate": sampleRate}
			if codec == "mp3" {
				format["bit_rate"], _ = strconv.Atoi(in.option("bit_rate"))
			}
			body["output_format"] = format
		}
	case "ark_audio", "ark_video":
		path = "/api/v3/contents/generations"
		if e.Protocol == "ark_video" {
			path += "/tasks"
			body["resolution"], body["ratio"] = in.option("resolution"), in.option("aspect_ratio")
		}
		body["duration"] = in.number("duration")
		content := []map[string]any{{"type": "text", "text": in.Prompt}}
		for i, f := range files {
			k := f.Kind + "_url"
			content = append(content, map[string]any{"type": k, "role": in.Assets[i].Role, k: map[string]string{"url": workbenchDataURI(f)}})
		}
		body["content"] = content
	case "grok_video", "compatible_video":
		body["prompt"], body["duration"], body["resolution"], body["aspect_ratio"] = in.Prompt, in.number("duration"), in.option("resolution"), in.option("aspect_ratio")
		if e.Protocol == "grok_video" {
			path = "/v1/videos/generations"
			if len(files) > 0 {
				body["image"] = grokMediaImageObject(workbenchDataURI(files[0]))
			}
		} else {
			path = "/v1/video/generations"
			var refs []string
			for i, f := range files {
				switch role := in.Assets[i].Role; role {
				case "first_frame", "last_frame":
					body[role] = workbenchDataURI(f)
				case "reference_image":
					refs = append(refs, workbenchDataURI(f))
				default:
					return nil, ErrWorkbenchInvalid
				}
			}
			if len(refs) > 0 {
				body["reference_images"] = refs
			}
		}
	default:
		return nil, ErrWorkbenchOption
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return workbenchHTTP(ctx, http.MethodPost, path, "application/json", bytes.NewReader(data))
}

func workbenchHTTP(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	r.RequestURI = path
	r.Host = "workbench.internal"
	r.RemoteAddr = "127.0.0.1:0"
	r.Header.Set("User-Agent", "CreationWorkbench/1.0")
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	return r, nil
}

func workbenchDataURI(f WorkbenchFile) string {
	return "data:" + f.MIME + ";base64," + base64.StdEncoding.EncodeToString(f.Content)
}

func workbenchGemini(e *WorkbenchExecution, files []WorkbenchFile) map[string]any {
	in := e.Input
	contents := make([]map[string]any, 0, len(in.Messages)+1)
	for _, m := range in.Messages {
		role := m.Role
		if role == "assistant" {
			role = "model"
		}
		contents = append(contents, map[string]any{"role": role, "parts": []map[string]string{{"text": m.Text}}})
	}
	parts := make([]map[string]any, 0, len(files)+1)
	for _, f := range files {
		parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": f.MIME, "data": base64.StdEncoding.EncodeToString(f.Content)}})
	}
	parts = append(parts, map[string]any{"text": in.Prompt})
	contents = append(contents, map[string]any{"role": "user", "parts": parts})
	var cfg map[string]any
	if e.Protocol == "gemini_image" {
		cfg = map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}, "imageConfig": map[string]string{"imageSize": in.option("size"), "aspectRatio": in.option("aspect_ratio")}}
	} else {
		cfg = map[string]any{"temperature": in.Parameters["temperature"], "maxOutputTokens": in.number("max_tokens")}
	}
	return map[string]any{"contents": contents, "generationConfig": cfg}
}

func workbenchImageParams(in WorkbenchCreate) map[string]any {
	params := map[string]any{}
	for _, k := range []string{"size", "quality", "background", "output_format", "moderation", "complexity", "input_fidelity"} {
		if v := in.option(k); v != "" && (v != "auto" || k == "quality" || k == "size") {
			params[k] = v
		}
	}
	if _, ok := in.Parameters["output_compression"]; ok && (in.option("output_format") == "webp" || in.option("output_format") == "jpeg") {
		params["output_compression"] = in.number("output_compression")
	}
	return params
}

func workbenchMultipart(ctx context.Context, e *WorkbenchExecution, path string, files []WorkbenchFile) (*http.Request, error) {
	var data bytes.Buffer
	w := multipart.NewWriter(&data)
	fields := workbenchImageParams(e.Input)
	fields["model"], fields["prompt"], fields["n"] = e.Model, e.Input.Prompt, 1
	for k, v := range fields {
		if err := w.WriteField(k, fmt.Sprint(v)); err != nil {
			return nil, err
		}
	}
	for i, f := range files {
		name := "image"
		if len(files) > 1 {
			name = "image[]"
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="source-%d.%s"`, name, i+1, strings.TrimPrefix(f.MIME, "image/")))
		header.Set("Content-Type", f.MIME)
		part, err := w.CreatePart(header)
		if err != nil {
			return nil, err
		}
		if _, err = part.Write(f.Content); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return workbenchHTTP(ctx, http.MethodPost, path, w.FormDataContentType(), bytes.NewReader(data.Bytes()))
}

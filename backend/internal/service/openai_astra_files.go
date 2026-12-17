package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openaivideo"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Stage only short-lived media, never a general-purpose file store. The
// scheduler does not know which account owns a turn until Responses arrives.
const (
	AstraFileLimit  = 32 << 20
	astraFileTTL    = 15 * time.Minute
	astraFilePrefix = "file-va-"
)

var (
	ErrAstraFileFull  = errors.New("media upload capacity reached")
	ErrAstraFileLarge = errors.New("media file exceeds 32 MiB")
	errAudioDisabled  = errors.New("audio input for Astra is disabled on this account")
	errMediaRef       = errors.New("media file unavailable, expired or incompatible with this input")
	errMediaUpload    = errors.New("upstream video upload failed")
)

type AstraFile struct {
	ID        string `json:"id"`
	Object    string `json:"object"`
	Purpose   string `json:"purpose"`
	Filename  string `json:"filename"`
	Bytes     int    `json:"bytes"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"`
}
type mediaOwner struct{ user, key, group int64 }

func ownerForMedia(k *APIKey) mediaOwner {
	if k == nil || k.GroupID == nil {
		return mediaOwner{}
	}
	return mediaOwner{k.UserID, k.ID, *k.GroupID}
}

type stagedMedia struct {
	AstraFile
	owner  mediaOwner
	mime   string
	data   []byte
	timer  *time.Timer
	upload chan struct{}
	// A provider file ID is valid only with the credentials used to create it.
	remote map[[32]byte]string
}
type astraFileStore struct {
	sync.Mutex
	files     map[string]*stagedMedia
	readers   int
	expanding int
}

func (s *OpenAIGatewayService) StageAstraFile(key *APIKey, r io.Reader) (AstraFile, error) {
	var empty AstraFile
	owner := ownerForMedia(key)
	if owner.key <= 0 || owner.user <= 0 || owner.group <= 0 {
		return empty, errMediaRef
	}
	store := &s.astraFiles
	store.Lock()
	if store.readers >= 3 {
		store.Unlock()
		return empty, ErrAstraFileFull
	}
	store.readers++
	store.Unlock()
	defer func() { store.Lock(); store.readers--; store.Unlock() }()
	data, err := io.ReadAll(io.LimitReader(r, AstraFileLimit+1))
	if err != nil {
		return empty, err
	}
	if len(data) > AstraFileLimit {
		return empty, ErrAstraFileLarge
	}
	mime := http.DetectContentType(data)
	ext := map[string]string{"audio/mpeg": "mp3", "audio/wave": "wav", "video/mp4": "mp4", "video/webm": "webm"}[mime]
	if ext == "" && len(data) > 3 && data[0] == 0xff && data[1]&0xe6 == 0xe2 {
		mime, ext = "audio/mpeg", "mp3"
	}
	if ext == "" {
		return empty, errors.New("expected MP3, WAV, MP4 or WebM media")
	}
	if ext == "wav" {
		mime = "audio/wav"
	}
	now := time.Now()
	id := astraFilePrefix + rand.Text()
	f := &stagedMedia{
		AstraFile: AstraFile{
			ID: id, Object: "file", Purpose: "user_data", Filename: "media." + ext,
			Bytes: len(data), CreatedAt: now.Unix(), ExpiresAt: now.Add(astraFileTTL).Unix(),
		},
		owner: owner, mime: mime, data: data, upload: make(chan struct{}, 1), remote: make(map[[32]byte]string),
	}
	store.Lock()
	defer store.Unlock()
	total, userBytes, count := cap(data), cap(data), 1
	for _, existing := range store.files {
		total += cap(existing.data)
		if existing.owner.user == owner.user {
			userBytes += cap(existing.data)
			count++
		}
	}
	if total > 192<<20 || userBytes > 64<<20 || count > 12 || len(store.files) >= 512 {
		return empty, ErrAstraFileFull
	}
	if store.files == nil {
		store.files = make(map[string]*stagedMedia)
	}
	store.files[id] = f
	f.timer = time.AfterFunc(astraFileTTL, func() { store.Lock(); delete(store.files, id); store.Unlock() })
	return f.AstraFile, nil
}
func (s *OpenAIGatewayService) RemoveAstraFile(key *APIKey, id string) bool {
	store := &s.astraFiles
	store.Lock()
	defer store.Unlock()
	if f := store.files[id]; f != nil && f.owner == ownerForMedia(key) {
		f.timer.Stop()
		delete(store.files, id)
		return true
	}
	return false
}

func astraAudioMode(account *Account) string {
	if account == nil || !account.IsOpenAIApiKey() {
		return ""
	}
	mode, _ := account.Extra[astraAudioModeKey].(string)
	return mode
}

// Only explicit Astra settings override Codex audio discovery on a Responses route.
func astraAudioInputOverride(account *Account, modelID string) (enabled, override bool) {
	mode := astraAudioMode(account)
	if (mode != "enabled" && mode != "disabled") || openai.GPT63ModelID(modelID) != "gpt-6.3-astra" {
		return false, false
	}
	return mode == "enabled", true
}

// model is the final mapped name, never apply an account mapping twice.
// WS ingress has already rewritten the model field before this point.
func (s *OpenAIGatewayService) resolveAstraFiles(ctx context.Context, c *gin.Context, a *Account, model string, body []byte) ([]byte, error) {
	disabled := astraAudioMode(a) == "disabled"
	if !disabled && !bytes.Contains(body, []byte("file-")) && !bytes.Contains(body, []byte(`\u`)) {
		return body, nil
	}
	type ref struct {
		part gjson.Result
		file *stagedMedia
	}
	var refs []ref
	// Borrow bridge bytes only for this conversion. No second retained copy.
	var releases []func()
	defer func() {
		for _, release := range releases {
			release()
		}
	}()
	var invalid bool
	var size, audioBytes int
	var audioBlocked bool
	if model == "" {
		model = gjson.GetBytes(body, "model").String()
	}
	if disabled {
		disabled = openai.GPT63ModelID(model) == "gpt-6.3-astra"
	}
	collect := func(part gjson.Result) {
		if disabled && part.Get("type").String() == "input_audio" {
			audioBlocked = true
			return
		}
		id := part.Get("file_id").String()
		bridgeFile := openaivideo.IsStoreFileID(id) && part.Get("type").String() == "input_video_reference"
		if !bridgeFile && !strings.HasPrefix(id, astraFilePrefix) {
			return
		}
		invalid = true
		if c == nil || a == nil || !a.IsOpenAIApiKey() || len(refs) >= 8 {
			return
		}
		v, _ := c.Get("api_key")
		key, _ := v.(*APIKey)
		var f *stagedMedia
		if bridgeFile {
			if key == nil || key.Group == nil || key.Group.Platform != PlatformOpenAI || key.GroupID == nil || key.Group.ID != *key.GroupID {
				return
			}
			secret := strings.TrimSpace(key.Key)
			if secret == "" {
				secret = fmt.Sprintf("id:%d", key.ID)
			}
			owner, ok := openaivideo.DeriveOwnerHash(key.UserID, key.ID, secret)
			data, release, found := s.VideoStore().AcquireForAstra(owner, ok, id, *key.GroupID)
			if !found {
				return
			}
			releases = append(releases, release)
			f = &stagedMedia{AstraFile: AstraFile{ID: id, Filename: "media.mp4", Bytes: len(data)}, mime: "video/mp4", data: data, upload: make(chan struct{}, 1), remote: make(map[[32]byte]string)}
		} else {
			store := &s.astraFiles
			store.Lock()
			f = store.files[id]
			store.Unlock()
			if f == nil || f.owner != ownerForMedia(key) || time.Now().Unix() >= f.ExpiresAt {
				return
			}
		}
		size += f.Bytes
		if size > AstraFileLimit {
			return
		}
		switch part.Get("type").String() {
		case "input_audio":
			audioBytes += f.Bytes
			if !strings.HasPrefix(f.mime, "audio/") || part.Get("audio_url").Exists() {
				return
			}
		case "input_video_reference":
			if !strings.HasPrefix(f.mime, "video/") || part.Get("execution").String() != "server" || part.Get("video_id").Exists() || part.Get("video_url").Exists() {
				return
			}
		default:
			return
		}
		// Reject nested/overlapping replacements before slicing or uploading.
		if len(refs) > 0 {
			prev := refs[len(refs)-1].part
			if part.Index < prev.Index+len(prev.Raw) {
				return
			}
		}
		if part.Index <= 0 || part.Index+len(part.Raw) > len(body) || !bytes.Equal(body[part.Index:part.Index+len(part.Raw)], []byte(part.Raw)) {
			return
		}
		refs = append(refs, ref{part, f})
		invalid = false
	}
	input := parseRawJSONView(body).Get("input")
	if !input.IsArray() {
		return body, nil
	}
	input.ForEach(func(_, item gjson.Result) bool {
		collect(item)
		if content := item.Get("content"); !invalid && content.IsArray() {
			content.ForEach(func(_, part gjson.Result) bool {
				collect(part)
				return !invalid && !audioBlocked
			})
		}
		return !invalid && !audioBlocked
	})
	if audioBlocked {
		return nil, errAudioDisabled
	}
	if invalid {
		return nil, errMediaRef
	}
	if len(refs) == 0 {
		return body, nil
	}
	if openai.GPT63ModelID(model) != "gpt-6.3-astra" || resolveUpstreamProtocol(a, APIProtocolResponses, model, nil) != APIProtocolResponses {
		return nil, errMediaRef
	}
	// Bound temporary allocations separately from retained media, even when
	// many requests refer to the same file. Rewrite only the referenced parts.
	store := &s.astraFiles
	outputSize := len(body) + base64.StdEncoding.EncodedLen(audioBytes)
	budget := outputSize + size - audioBytes
	store.Lock()
	if store.expanding+budget > 96<<20 {
		store.Unlock()
		return nil, ErrAstraFileFull
	}
	store.expanding += budget
	store.Unlock()
	defer func() { store.Lock(); store.expanding -= budget; store.Unlock() }()
	out := make([]byte, 0, outputSize+len(refs)*256)
	pos := 0
	for _, r := range refs {
		part := r.part
		out = append(out, body[pos:part.Index]...)
		pos = part.Index + len(part.Raw)
		if strings.HasPrefix(r.file.mime, "audio/") {
			cleaned, err := sjson.Delete(part.Raw, "file_id")
			if err != nil {
				return nil, errMediaRef
			}
			out = append(out, cleaned[:len(cleaned)-1]...)
			out = append(out, `,"audio_url":"data:`...)
			out = append(out, r.file.mime...)
			out = append(out, ";base64,"...)
			out = base64.StdEncoding.AppendEncode(out, r.file.data)
			out = append(out, '"', '}')
		} else {
			id, err := s.uploadAstraVideo(ctx, a, r.file)
			if err != nil {
				return nil, err
			}
			updated, err := sjson.Set(part.Raw, "file_id", id)
			if err != nil {
				return nil, errMediaRef
			}
			out = append(out, updated...)
		}
	}
	return append(out, body[pos:]...), nil
}

func (s *OpenAIGatewayService) uploadAstraVideo(ctx context.Context, a *Account, f *stagedMedia) (string, error) {
	base, err := s.validateUpstreamBaseURL(a.GetOpenAIBaseURL())
	token := a.GetOpenAIProtocolAPIKey()
	if err != nil || token == "" {
		return "", errMediaUpload
	}
	scope := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s", a.ID, base, token)))
	// Serialize uploads per file without trapping canceled requests and their
	// expansion budget behind a slow upstream.
	select {
	case f.upload <- struct{}{}:
		defer func() { <-f.upload }()
	case <-ctx.Done():
		return "", errMediaUpload
	}
	if id := f.remote[scope]; id != "" {
		return id, nil
	}
	if ctx.Err() != nil || len(f.remote) >= 8 {
		return "", errMediaUpload
	}
	var data bytes.Buffer
	data.Grow(len(f.data) + 2048)
	m := multipart.NewWriter(&data)
	_ = m.WriteField("purpose", "user_data")
	_ = m.WriteField("expires_after[anchor]", "created_at")
	_ = m.WriteField("expires_after[seconds]", "3600")
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Disposition", `form-data; name="file"; filename="`+f.Filename+`"`)
	hdr.Set("Content-Type", f.mime)
	part, err := m.CreatePart(hdr)
	if err != nil {
		return "", errMediaUpload
	}
	if _, err = part.Write(f.data); err != nil {
		return "", errMediaUpload
	}
	if m.Close() != nil {
		return "", errMediaUpload
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, buildOpenAIEndpointURL(base, "/v1/files"), &data)
	if err != nil {
		return "", errMediaUpload
	}
	req.Header.Set("Authorization", "Bearer "+token)
	a.ApplyHeaderOverrides(ctx, req.Header)
	req.Header.Set("Content-Type", m.FormDataContentType())
	proxy := ""
	if a.ProxyID != nil && a.Proxy != nil {
		proxy = a.Proxy.URL()
	}
	res, err := s.doOpenAIUpstream(req, proxy, a)
	if err != nil {
		return "", errMediaUpload
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", errMediaUpload
	}
	reply, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	id := gjson.GetBytes(reply, "id").String()
	if err != nil || !gjson.ValidBytes(reply) || !strings.HasPrefix(id, "file-") || len(id) > 256 {
		return "", errMediaUpload
	}
	f.remote[scope] = id
	return id, nil
}

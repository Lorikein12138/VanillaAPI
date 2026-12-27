package service

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

var errMediaReceipt = errors.New("invalid media receipt")
var mediaTimeValue = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,3})?$`)

type mediaFile struct {
	Tier string `json:"-"`
	URL  string `json:"url,omitempty"`
	B64  string `json:"b64_json,omitempty"`
}

type mediaReceipt struct {
	ID     string
	Failed bool
	// Unusable means that a completed response cannot be delivered. It is
	// distinct from a transport failure or an ambiguous submission identity.
	Unusable    bool
	Files       []mediaFile
	DurationMS  int64
	Binary      []byte
	ContentType string
}

type mediaEnvelope struct {
	id              string
	pending, failed bool
}

func (e *mediaEnvelope) acceptID(v gjson.Result) error {
	if !v.Exists() || v.Type == gjson.Null {
		return nil
	}
	raw := v.String()
	if (v.Type != gjson.String && v.Type != gjson.Number) || len(raw) > 128 || !isSafeUpstreamPathSegment(raw) || e.id != "" && e.id != raw {
		return errMediaReceipt
	}
	e.id = raw
	return nil
}

// Only recognized envelope objects govern the entire receipt. Individual
// array items are independent files and are filtered by mediaArtifacts.
func parseMediaEnvelope(root gjson.Result) (mediaEnvelope, error) {
	var e mediaEnvelope
	if err := e.acceptID(root.Get("data.0.task_no")); err != nil {
		return mediaEnvelope{}, err
	}
	incomplete := false
	for _, path := range []string{"", "data", "job", "data.job", "task", "data.task", "result", "data.result", "output", "outputs", "data.output", "data.outputs", "job.output", "job.outputs", "data.job.output", "data.job.outputs", "task.output", "task.outputs"} {
		obj := root
		if path != "" {
			obj = root.Get(path)
		}
		if !obj.IsObject() {
			continue
		}
		if path == "job" || path == "data.job" || path == "task" || path == "data.task" {
			if err := e.acceptID(obj.Get("id")); err != nil {
				return mediaEnvelope{}, err
			}
		}
		for _, field := range []string{"task_no", "task_id", "error.task_no", "error.task_id", "error.data.task_no"} {
			if err := e.acceptID(obj.Get(field)); err != nil {
				return mediaEnvelope{}, err
			}
		}
		for _, field := range []string{"status", "state"} {
			status := strings.ToLower(strings.TrimSpace(obj.Get(field).Str))
			switch status {
			case "cancelled", "canceled", "failed", "failure", "expired", "rejected", "error":
				e.failed = true
			default:
				if status != "" && !mediaSuccessStatus(status) {
					e.pending = true
				}
			}
		}
		if v := obj.Get("error"); mediaHasError(v) {
			if strings.EqualFold(v.Get("code").Str, "task_incomplete") || strings.EqualFold(v.Str, "task_incomplete") {
				incomplete = true
			} else {
				e.failed = true
			}
		}
	}
	if incomplete {
		e.pending, e.failed = true, false
	}
	return e, nil
}

func mediaTaskIdentity(root gjson.Result) (string, error) {
	e, err := parseMediaEnvelope(root)
	return e.id, err
}

// Read only explicit billing or usage evidence. Never walk arbitrary request
// echoes or infer billable time from a file, an estimate or a requested duration.
func mediaDurationMS(root gjson.Result, headers http.Header) (int64, error) {
	var ms int64
	accept := func(raw string, seconds bool) error {
		if !mediaTimeValue.MatchString(raw) {
			return errMediaReceipt
		}
		d, err := decimal.NewFromString(raw)
		if err != nil {
			return errMediaReceipt
		}
		if seconds {
			d = d.Shift(3)
		}
		n := d.IntPart()
		if !d.IsInteger() || n <= 0 || n > 3600000 || ms != 0 && ms != n {
			return errMediaReceipt
		}
		ms = n
		return nil
	}
	for _, prefix := range []string{"", "data.", "job.", "output.", "data.output."} {
		for _, path := range []string{"usage.billable_duration_ms", "usage.billable_seconds", "usage.audio_duration_ms", "billing.duration_ms", "billing.billable_seconds", "billable_duration_ms", "billable_seconds"} {
			v := root.Get(prefix + path)
			if !v.Exists() || v.Type == gjson.Null {
				continue
			}
			if err := accept(v.String(), strings.HasSuffix(path, "seconds")); err != nil {
				return 0, err
			}
		}
	}
	for _, key := range []string{"X-Billable-Duration-Ms", "X-Billable-Seconds"} {
		for _, v := range headers.Values(key) {
			if err := accept(v, strings.HasSuffix(key, "Seconds")); err != nil {
				return 0, err
			}
		}
	}
	return ms, nil
}

func mediaWAVHasSamples(data []byte) bool {
	if len(data) < 12 || string(data[8:12]) != "WAVE" {
		return false
	}
	// Metadata chunks may precede the sample chunk. A header alone, even if
	// it declares a nonzero data length, is not a usable audio response.
	for chunks := data[12:]; len(chunks) >= 8; {
		size := uint64(binary.LittleEndian.Uint32(chunks[4:8]))
		remaining := uint64(len(chunks) - 8)
		if string(chunks[:4]) == "data" {
			return remaining > 0 && size > 0 && (size <= remaining || size == 0xffffffff)
		}
		padded := size + size%2
		if padded > remaining {
			return false
		}
		chunks = chunks[8+padded:]
	}
	return false
}

func validMediaBytes(data []byte, image bool, typ string) bool {
	if len(data) < 4 {
		return false
	}
	if image {
		if len(data) > 12 && detectedImageContentType(data) != "" {
			return true
		}
		if len(data) > 12 && string(data[4:8]) == "ftyp" {
			switch string(data[8:12]) {
			case "heic", "heix", "avif", "avis", "mif1":
				return true
			}
		}
		trimmed := bytes.TrimSpace(data)
		return bytes.HasPrefix(trimmed, []byte("<svg")) && bytes.HasSuffix(trimmed, []byte("</svg>"))
	}
	if utf8.Valid(data) && bytes.IndexFunc(data, func(r rune) bool { return !unicode.IsPrint(r) && !unicode.IsSpace(r) }) < 0 {
		return false
	}
	switch strings.ToLower(typ) {
	case "pcm", "audio/pcm", "audio/x-pcm", "audio/l16", "audio/l24", "audio/l32", "audio/basic", "audio/mulaw", "audio/alaw":
		// Raw samples have no magic bytes. Accept silence, but not an error
		// page or diagnostic string labelled as PCM.
		return true
	}
	switch string(data[:4]) {
	case "RIFF", "RF64":
		return mediaWAVHasSamples(data)
	case "FORM":
		return len(data) > 12 && (string(data[8:12]) == "AIFF" || string(data[8:12]) == "AIFC")
	case "OggS", "fLaC", ".snd", "caff", "\x1a\x45\xdf\xa3":
		return len(data) > 8
	}
	// MPEG/ADTS frame sync, ID3 tags, and ISO media containers.
	return len(data) > 7 && data[0] == 0xff && data[1]&0xe0 == 0xe0 ||
		len(data) > 10 && string(data[:3]) == "ID3" && data[3] <= 4 ||
		len(data) > 12 && string(data[4:8]) == "ftyp"
}

func mediaHasError(v gjson.Result) bool {
	return v.Exists() && v.Type != gjson.Null && v.Type != gjson.False && v.Raw != "{}" && v.Raw != `""`
}

func mediaArtifacts(root gjson.Result, image bool) []mediaFile {
	seen := map[string]bool{}
	var files []mediaFile
	kind := "audio"
	if image {
		kind = "image"
	}
	add := func(v gjson.Result) {
		if v.Get("preview").Bool() || v.Get("is_preview").Bool() || mediaHasError(v.Get("error")) {
			return
		}
		switch strings.ToLower(v.Get("type").String()) {
		case "preview", "thumbnail", "layer", "mask", "partial":
			return
		}
		for _, key := range []string{"status", "state"} {
			if status := strings.ToLower(v.Get(key).String()); status != "" && !mediaSuccessStatus(status) {
				return
			}
		}
		var file mediaFile
		if image {
			file.Tier, _ = ClassifyImageBillingTier(v.Get("size").String())
			if file.Tier == "" {
				file.Tier, _ = ClassifyImageBillingTier(v.Get("width").String() + "x" + v.Get("height").String())
			}
		}
		raw := v.Get("url")
		if !raw.Exists() {
			raw = v.Get(kind + "_url")
		}
		if image && !raw.Exists() {
			raw = v.Get("svg_url")
		}
		if v.Type == gjson.String {
			raw = v
		}
		if raw.Type == gjson.String {
			u, err := url.Parse(raw.Str)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" {
				return
			}
			file.URL = raw.Str
		} else if encoded := v.Get("b64_json"); encoded.Type == gjson.String && encoded.Str != "" {
			data, err := base64.StdEncoding.DecodeString(encoded.Str)
			typ := firstNonEmptyString(v.Get("mime_type").Str, v.Get("content_type").Str, v.Get("format").Str)
			if err != nil || !validMediaBytes(data, image, typ) {
				return
			}
			file.B64 = encoded.Str
		} else {
			return
		}
		key := file.URL + file.B64
		if !seen[key] {
			seen[key] = true
			files = append(files, file)
		}
	}
	// Lists take precedence over the first-result shortcut, previews and layers.
	for _, prefix := range []string{"output.", "data.output.", "data.", "job.output.", "outputs.", "data.outputs.", ""} {
		for _, suffix := range []string{kind + "s", "outputs", "data"} {
			if arr := root.Get(prefix + suffix); arr.IsArray() {
				items := arr.Array()
				for _, v := range items {
					add(v)
				}
				if len(items) > 0 {
					return files
				}
			}
		}
	}
	for _, path := range []string{"output", "data.output", "outputs", "data.outputs", "job.output", "data", "result"} {
		add(root.Get(path))
		if len(files) > 0 {
			return files
		}
	}
	if image && root.Get("svg_url").Exists() || root.Get(kind+"_url").Exists() || root.Get("b64_json").Exists() {
		add(root)
	}
	return files
}

func mediaSuccessStatus(status string) bool {
	switch status {
	case "success", "succeeded", "completed", "complete", "done", "ready", "finished":
		return true
	}
	return false
}

func parseMediaReceipt(body []byte, h http.Header, mode BillingMode) (mediaReceipt, error) {
	var r mediaReceipt
	typ := strings.ToLower(strings.TrimSpace(strings.SplitN(h.Get("Content-Type"), ";", 2)[0]))
	if mode != BillingModeImage && (strings.HasPrefix(typ, "audio/") || typ == "application/octet-stream") && !gjson.ValidBytes(body) {
		if !validMediaBytes(body, false, typ) {
			r.Unusable = true
			return r, errMediaReceipt
		}
		if mode == BillingModeAudio {
			ms, err := mediaDurationMS(gjson.Result{}, h)
			if err != nil || ms == 0 {
				r.Unusable = true
				return r, errMediaReceipt
			}
			r.DurationMS = ms
		}
		r.Binary = body
		r.ContentType = typ
		return r, nil
	}
	canonical, err := canonicalCompatibleVideoJSON(body)
	if err != nil {
		trimmed := bytes.TrimSpace(body)
		r.Unusable = len(trimmed) == 0 || trimmed[0] != '{' && trimmed[0] != '['
		return r, errMediaReceipt
	}
	root := gjson.ParseBytes(canonical)
	envelope, err := parseMediaEnvelope(root)
	if err != nil {
		return r, err
	}
	r.ID, r.Failed = envelope.id, envelope.failed
	if envelope.pending || r.Failed {
		return r, nil
	}
	if mode == BillingModeAudio {
		r.DurationMS, err = mediaDurationMS(root, h)
		if err != nil || r.DurationMS == 0 {
			r.Unusable = true
			return r, err
		}
	}
	r.Files = mediaArtifacts(root, mode == BillingModeImage)
	r.Unusable = len(r.Files) == 0
	return r, nil
}

// IsSynchronousImageResult prevents legacy image handlers from turning a
// remote task acknowledgement or a failed response into a billable result.
func IsSynchronousImageResult(status int, body []byte) bool {
	if status == http.StatusAccepted || !gjson.ValidBytes(body) {
		return false
	}
	envelope, err := parseMediaEnvelope(gjson.ParseBytes(body))
	return err == nil && envelope.id == "" && !envelope.pending && !envelope.failed
}

func (r mediaReceipt) outputTier() string {
	best := ""
	for _, file := range r.Files {
		if imageTierRank(file.Tier) > imageTierRank(best) {
			best = file.Tier
		}
	}
	return best
}

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"github.com/google/uuid"
	_ "golang.org/x/image/webp"
)

func workbenchMediaType(data []byte) (kind, mime, ext string) {
	if len(data) < 12 || len(data) > WorkbenchFileLimit {
		return
	}
	if len(data) <= WorkbenchImageLimit {
		if cfg, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil &&
			cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 16384 && cfg.Height <= 16384 && int64(cfg.Width)*int64(cfg.Height) <= 64000000 {
			switch format {
			case "png", "webp":
				return "image", "image/" + format, format
			case "jpeg":
				return "image", "image/jpeg", "jpg"
			}
		}
	}
	if string(data[4:8]) == "ftyp" && len(data) >= 24 {
		// Require a media track and actual media payload, not just a forged ftyp.
		var hasVideo, hasAudio, hasData bool
		for left := data; len(left) >= 8; {
			n := uint64(binary.BigEndian.Uint32(left[:4]))
			head := uint64(8)
			switch n {
			case 0:
				n = uint64(len(left))
			case 1:
				if len(left) < 16 {
					return
				}
				n, head = binary.BigEndian.Uint64(left[8:16]), 16
			}
			if n < head || n > uint64(len(left)) {
				return
			}
			switch string(left[4:8]) {
			case "moov":
				hasVideo = bytes.Contains(left[head:n], []byte("vide"))
				hasAudio = bytes.Contains(left[head:n], []byte("soun"))
			case "mdat":
				hasData = n > head
			}
			left = left[n:]
		}
		if hasData && hasVideo {
			return "video", "video/mp4", "mp4"
		}
		if hasData && hasAudio {
			return "audio", "audio/mp4", "m4a"
		}
	}
	if len(data) > 44 && bytes.HasPrefix(data, []byte("RIFF")) && string(data[8:12]) == "WAVE" &&
		bytes.Contains(data[12:], []byte("fmt ")) && bytes.Contains(data[12:], []byte("data")) {
		return "audio", "audio/wav", "wav"
	}
	if len(data) > 32 && (bytes.HasPrefix(data, []byte("ID3")) || data[0] == 255 && data[1]&0xe0 == 0xe0) {
		if data[0] == 255 && data[1]&0xf6 == 0xf0 {
			return "audio", "audio/aac", "aac"
		}
		return "audio", "audio/mpeg", "mp3"
	}
	if bytes.HasPrefix(data, []byte("OggS")) && (bytes.Contains(data, []byte("OpusHead")) || bytes.Contains(data, []byte("vorbis"))) {
		return "audio", "audio/ogg", "ogg"
	}
	if bytes.HasPrefix(data, []byte("fLaC")) {
		return "audio", "audio/flac", "flac"
	}
	return
}

func newWorkbenchFile(name string, data []byte, upload bool) (WorkbenchFile, error) {
	kind, mimeType, ext := workbenchMediaType(data)
	if kind == "" || upload && kind == "audio" {
		return WorkbenchFile{}, ErrWorkbenchInvalid
	}
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSuffix(name, path.Ext(name))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if runes := []rune(name); len(runes) > 80 {
		name = string(runes[:80])
	}
	if name == "" {
		name = kind
	}
	return WorkbenchFile{WorkbenchAsset: WorkbenchAsset{ID: uuid.NewString(), Kind: kind, MIME: mimeType, Name: name + "." + ext, Size: int64(len(data))}, Content: data}, nil
}

// In addition to the shared private-IP policy reject non-routable, transition
// and translation ranges. The same check runs on the actual dialed address.
var workbenchReservedNetworks = mustParseCIDRs([]string{
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24",
	"224.0.0.0/4", "240.0.0.0/4", "::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/32", "2001:db8::/32", "2002::/16",
})

func workbenchPublicIP(ip net.IP) bool {
	if !ip.IsGlobalUnicast() || isPrivateIP(ip) {
		return false
	}
	for _, block := range workbenchReservedNetworks {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

type workbenchMediaOriginKey struct{}

// A new holder belongs to just one gateway request. It is never populated
// from a request parameter, a response value or a caller-supplied header.
func withWorkbenchMediaOrigin(ctx context.Context) context.Context {
	return context.WithValue(ctx, workbenchMediaOriginKey{}, new(atomic.Pointer[url.URL]))
}

func setWorkbenchMediaOrigin(ctx context.Context, validatedBase string) {
	holder, _ := ctx.Value(workbenchMediaOriginKey{}).(*atomic.Pointer[url.URL])
	if holder == nil {
		return
	}
	base, err := url.Parse(validatedBase)
	if err == nil && base.User == nil && (base.Scheme == "https" || base.Scheme == "http") {
		holder.Store(&url.URL{Scheme: base.Scheme, Host: base.Host})
	} else {
		holder.Store(nil)
	}
}

// External media and every redirect require HTTPS on its standard port.
// Only the initial URL may use the exact origin the selected account already
// uses, after gateway URL-policy validation. Private IPs are always refused.
func workbenchArtifactURL(ctx context.Context, u *url.URL) bool {
	if workbenchMediaURL(u) {
		return true
	}
	holder, _ := ctx.Value(workbenchMediaOriginKey{}).(*atomic.Pointer[url.URL])
	if holder == nil || !workbenchPublicMediaHost(u) {
		return false
	}
	base := holder.Load()
	return base != nil && base.Scheme == u.Scheme && strings.EqualFold(base.Host, u.Host)
}
func workbenchMediaURL(u *url.URL) bool {
	return workbenchPublicMediaHost(u) && u.Scheme == "https" && (u.Port() == "" || u.Port() == "443")
}
func workbenchPublicMediaHost(u *url.URL) bool {
	if u == nil || u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return false
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if host == "" || strings.Contains(host, "%") || isBlockedHostname(host) {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return workbenchPublicIP(ip)
	}
	return strings.Contains(host, ".") && !strings.HasSuffix(strings.ToLower(host), ".local")
}

func newWorkbenchMediaClient() *http.Client {
	// This transport never uses environment proxies and never inherits gateway
	// cookies or headers. Check DNS results at connect time on every redirect.
	tr := newImageDownloadBaseTransport(func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil || !workbenchPublicIP(net.ParseIP(host)) {
			return errors.New("invalid media address")
		}
		return nil
	})
	tr.MaxResponseHeaderBytes = 64 << 10
	tr.ResponseHeaderTimeout = 20 * time.Second
	return &http.Client{Transport: tr, Timeout: 90 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 || !workbenchMediaURL(req.URL) {
			return errors.New("invalid media redirect")
		}
		req.Header.Del("Referer")
		return nil
	}}
}

func readWorkbenchMedia(ctx context.Context, client *http.Client, raw string, b64 bool, limit int) ([]byte, error) {
	if limit <= 0 || raw == "" {
		return nil, ErrWorkbenchInvalid
	}
	if strings.HasPrefix(raw, "data:") {
		prefix, payload, ok := strings.Cut(raw, ",")
		if !ok || !strings.HasSuffix(prefix, ";base64") {
			return nil, ErrWorkbenchInvalid
		}
		raw, b64 = payload, true
	}
	if b64 {
		if len(raw) > base64.StdEncoding.EncodedLen(limit) {
			return nil, ErrWorkbenchInvalid
		}
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(data) > limit {
			return nil, ErrWorkbenchInvalid
		}
		return data, nil
	}
	if client == nil || len(raw) > 16384 {
		return nil, ErrWorkbenchInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil || !workbenchArtifactURL(ctx, req.URL) {
		return nil, ErrWorkbenchInvalid
	}
	resp, err := client.Do(req) //nolint:gosec // only validated delivery origins, with a guarded socket and redirects
	if err != nil {
		return nil, ErrWorkbenchUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > int64(limit) {
		return nil, ErrWorkbenchUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil || len(data) > limit {
		return nil, ErrWorkbenchUnavailable
	}
	return data, nil
}

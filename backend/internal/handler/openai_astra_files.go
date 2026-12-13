package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// AstraMediaFile implements the upload and deletion subset needed by Responses.
// Never echo client filenames or multipart content into diagnostics.
func (h *OpenAIGatewayHandler) AstraMediaFile(c *gin.Context) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil || key.Group.Platform != service.PlatformOpenAI || key.GroupID == nil {
		h.errorResponse(c, 403, "permission_error", "Media files require an OpenAI group")
		return
	}
	if c.Request.Method == http.MethodDelete {
		id := c.Param("file_id")
		if !h.gatewayService.RemoveAstraFile(key, id) {
			h.errorResponse(c, 404, "not_found_error", "File not found")
			return
		}
		c.JSON(200, gin.H{"object": "file", "id": id, "deleted": true})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.AstraFileLimit+(64<<10))
	reader, err := c.Request.MultipartReader()
	if err != nil {
		h.errorResponse(c, 400, "invalid_request_error", "Expected multipart/form-data")
		return
	}
	var file service.AstraFile
	var purpose bool
	for {
		part, e := reader.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			err = e
			break
		}
		if part.FormName() == "purpose" && !purpose {
			data, e := io.ReadAll(io.LimitReader(part, 10))
			if e == nil && string(data) == "user_data" {
				purpose = true
				continue
			}
		} else if part.FormName() == "file" && file.ID == "" {
			file, err = h.gatewayService.StageAstraFile(key, part)
			if err != nil {
				break
			}
			continue
		}
		err = errors.New("unexpected form field")
		break
	}
	if err != nil || !purpose || file.ID == "" {
		if file.ID != "" {
			h.gatewayService.RemoveAstraFile(key, file.ID)
		}
		var limit *http.MaxBytesError
		switch {
		case errors.Is(err, service.ErrAstraFileFull):
			h.errorResponse(c, 429, "rate_limit_error", err.Error())
		case errors.Is(err, service.ErrAstraFileLarge) || errors.As(err, &limit):
			h.errorResponse(c, 413, "invalid_request_error", service.ErrAstraFileLarge.Error())
		default:
			h.errorResponse(c, 400, "invalid_request_error", "Expected purpose=user_data and one MP3, WAV, MP4 or WebM file")
		}
		return
	}
	c.JSON(200, file)
}

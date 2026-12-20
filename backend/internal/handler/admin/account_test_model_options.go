package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) respondOpenAIAccountTestModels(c *gin.Context, account *service.Account, models []openai.Model) {
	type option struct {
		openai.Model
		ImageOutput bool `json:"image_output"`
	}
	options := make([]option, 0, len(models))
	for _, model := range models {
		options = append(options, option{Model: model, ImageOutput: h.accountTestService.AccountTestImageCapability(c.Request.Context(), account, model.ID)})
	}
	response.Success(c, options)
}

func (h *AccountHandler) respondGeminiAccountTestModels(c *gin.Context, account *service.Account, models []geminicli.Model) {
	type option struct {
		geminicli.Model
		ImageOutput bool `json:"image_output"`
	}
	options := make([]option, 0, len(models))
	for _, model := range models {
		options = append(options, option{Model: model, ImageOutput: h.accountTestService.AccountTestImageCapability(c.Request.Context(), account, model.ID)})
	}
	response.Success(c, options)
}

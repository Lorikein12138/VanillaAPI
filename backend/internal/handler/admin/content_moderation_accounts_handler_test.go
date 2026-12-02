//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type moderationAccountsHandlerSettingRepo struct {
	service.SettingRepository
	mu     sync.Mutex
	values map[string]string
}

func (r *moderationAccountsHandlerSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.values[key]
	if !ok {
		return "", service.ErrSettingNotFound
	}
	return v, nil
}

func (r *moderationAccountsHandlerSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *moderationAccountsHandlerSettingRepo) Set(_ context.Context, key, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.values[key] = value
	return nil
}

type moderationAccountsHandlerStubRepo struct {
	service.ContentModerationRepository
	accounts     []service.ContentModerationExcludedAccount
	lastFilter   service.ContentModerationAccountSearchFilter
	displayError error
}

func (r *moderationAccountsHandlerStubRepo) SearchModerationAccounts(
	_ context.Context,
	filter service.ContentModerationAccountSearchFilter,
) ([]service.ContentModerationExcludedAccount, error) {
	r.lastFilter = filter
	return r.accounts, nil
}

func (r *moderationAccountsHandlerStubRepo) ListModerationAccountsByIDs(
	_ context.Context,
	ids []int64,
) ([]service.ContentModerationExcludedAccount, error) {
	if r.displayError != nil {
		return nil, r.displayError
	}
	byID := make(map[int64]service.ContentModerationExcludedAccount, len(r.accounts))
	for _, item := range r.accounts {
		byID[item.ID] = item
	}
	out := make([]service.ContentModerationExcludedAccount, 0, len(ids))
	for _, id := range ids {
		if item, ok := byID[id]; ok {
			out = append(out, item)
		}
	}
	return out, nil
}

func TestContentModerationHandler_SavesConfigWhenAccountDisplayLookupFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	settings := &moderationAccountsHandlerSettingRepo{values: map[string]string{}}
	repo := &moderationAccountsHandlerStubRepo{displayError: errors.New("display lookup unavailable")}
	svc := service.NewContentModerationService(settings, repo, nil, nil, nil, nil, nil, nil)
	t.Cleanup(func() { require.NoError(t, svc.Shutdown(context.Background())) })
	h := NewContentModerationHandler(svc)
	router := gin.New()
	router.PUT("/config", h.UpdateConfig)
	router.GET("/config", h.GetConfig)

	update := httptest.NewRequest(http.MethodPut, "/config", bytes.NewBufferString(`{"excluded_account_ids":[35]}`))
	update.Header.Set("Content-Type", "application/json")
	for _, req := range []*http.Request{update, httptest.NewRequest(http.MethodGet, "/config", nil)} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body struct {
			Data service.ContentModerationConfigView `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, []int64{35}, body.Data.ExcludedAccountIDs)
		require.Equal(t, []service.ContentModerationExcludedAccount{{ID: 35, Name: "#35"}}, body.Data.ExcludedAccounts)
	}
	saved, err := settings.GetValue(context.Background(), service.SettingKeyContentModerationConfig)
	require.NoError(t, err)
	require.Contains(t, saved, `"excluded_account_ids":[35]`)
	require.True(t, svc.IsAccountExcluded(context.Background(), 35))
}

func TestContentModerationHandler_ExcludedAccountsConfigAndSearch(t *testing.T) {
	gin.SetMode(gin.TestMode)

	settingRepo := &moderationAccountsHandlerSettingRepo{values: map[string]string{}}
	modRepo := &moderationAccountsHandlerStubRepo{
		accounts: []service.ContentModerationExcludedAccount{
			{ID: 12, Name: "Claude-OAuth-A", Platform: "anthropic", Type: "oauth"},
			{ID: 35, Name: "OpenAI-Key-B", Platform: "openai", Type: "apikey"},
		},
	}
	svc := service.NewContentModerationService(settingRepo, modRepo, nil, nil, nil, nil, nil, nil)
	h := NewContentModerationHandler(svc)

	router := gin.New()
	router.GET("/config", h.GetConfig)
	router.PUT("/config", h.UpdateConfig)
	router.GET("/accounts/search", h.SearchAccounts)

	// 1. 按所选分组模糊搜索账户（OAuth + API Key）
	recSearch := httptest.NewRecorder()
	reqSearch := httptest.NewRequest(http.MethodGet, "/accounts/search?search=key&group_ids=3,8&limit=15", nil)
	router.ServeHTTP(recSearch, reqSearch)
	require.Equal(t, http.StatusOK, recSearch.Code)
	require.Equal(t, "key", modRepo.lastFilter.Search)
	require.False(t, modRepo.lastFilter.AllGroups)
	require.Equal(t, []int64{3, 8}, modRepo.lastFilter.GroupIDs)
	require.Equal(t, 15, modRepo.lastFilter.Limit)

	// 非法 group_ids 返回 400
	recBad := httptest.NewRecorder()
	router.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "/accounts/search?group_ids=abc", nil))
	require.Equal(t, http.StatusBadRequest, recBad.Code)

	// 2. 更新配置写入 excluded_account_ids 并验证 GET /config 正确回显详情
	payload, err := json.Marshal(map[string]any{
		"excluded_account_ids": []int64{12, 35},
	})
	require.NoError(t, err)
	recUpdate := httptest.NewRecorder()
	reqUpdate := httptest.NewRequest(http.MethodPut, "/config", bytes.NewReader(payload))
	reqUpdate.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recUpdate, reqUpdate)
	require.Equal(t, http.StatusOK, recUpdate.Code)

	recGet := httptest.NewRecorder()
	router.ServeHTTP(recGet, httptest.NewRequest(http.MethodGet, "/config", nil))
	require.Equal(t, http.StatusOK, recGet.Code)

	var resp struct {
		Data service.ContentModerationConfigView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recGet.Body.Bytes(), &resp))
	require.Equal(t, []int64{12, 35}, resp.Data.ExcludedAccountIDs)
	require.Len(t, resp.Data.ExcludedAccounts, 2)
	require.Equal(t, "Claude-OAuth-A", resp.Data.ExcludedAccounts[0].Name)
	require.Equal(t, "OpenAI-Key-B", resp.Data.ExcludedAccounts[1].Name)
}

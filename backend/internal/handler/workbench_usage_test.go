//go:build unit

package handler

import (
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchUsageFilterAndPublicAttribution(t *testing.T) {
	id := uuid.NewString()
	h := &UsageHandler{}
	for _, tc := range []struct {
		query string
		valid bool
	}{
		{"source=workbench&workbench_job_id=" + id, true},
		{"source=workbench&workbench_job_id=invalid", false},
		{"workbench_job_id=" + id, false},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/api/v1/usage/stats?"+tc.query, nil)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 15})
		f, ok := h.parseUserUsageFilters(c, true)
		require.Equal(t, tc.valid, ok)
		if ok {
			require.Equal(t, int64(15), f.Filters.UserID)
			require.Equal(t, "workbench", f.Filters.Source)
			require.Equal(t, id, f.Filters.WorkbenchJobID)
			require.Nil(t, f.Filters.StartTime)
		}
	}
	row := dto.UsageLogFromService(&service.UsageLog{WorkbenchJobID: id, APIKey: &service.APIKey{Name: service.WorkbenchKeyName}})
	require.Equal(t, "workbench", row.Source)
	require.Equal(t, id, row.WorkbenchJobID)
	row = dto.UsageLogFromService(&service.UsageLog{APIKey: &service.APIKey{Name: service.WorkbenchKeyName}})
	require.Empty(t, row.Source)
	require.Empty(t, row.WorkbenchJobID)
}

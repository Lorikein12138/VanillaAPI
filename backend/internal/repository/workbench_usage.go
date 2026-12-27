package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func workbenchUsageCondition(args []any, filters UsageLogFilters, table string) (string, []any) {
	if filters.Source != "workbench" {
		return "", args
	}
	// table is internal, never derived from a request.
	if table != "ul" {
		table = "usage_logs"
	}
	match := fmt.Sprintf(`EXISTS (SELECT 1 FROM workbench_jobs wb WHERE wb.user_id=%[1]s.user_id AND wb.api_key_id=%[1]s.api_key_id AND wb.billing_request_id=%[1]s.request_id`, table)
	if filters.WorkbenchJobID != "" {
		args = append(args, filters.WorkbenchJobID)
		match += fmt.Sprintf(" AND wb.id=$%d", len(args))
	}
	return match + ")", args
}

func appendWorkbenchUsageConditions(conditions []string, args []any, filters UsageLogFilters) ([]string, []any) {
	q, args := workbenchUsageCondition(args, filters, "usage_logs")
	if q != "" {
		conditions = append(conditions, q)
	}
	return conditions, args
}

func filterWorkbenchUsage(query string, args []any, filters UsageLogFilters, table string) (string, []any) {
	q, args := workbenchUsageCondition(args, filters, table)
	if q != "" {
		query += " AND " + q
	}
	return query, args
}

// The standard key loader intentionally excludes deleted keys. Look up only
// missing associations in one batch, using the gateway's actual billing IDs.
func (r *usageLogRepository) workbenchUsageKeys(ctx context.Context, logs []service.UsageLog) error {
	type ref struct {
		uid, keyID int64
		requestID  string
	}
	refs := make(map[ref]int)
	var terms []string
	var args []any
	for i := range logs {
		l := &logs[i]
		if l.APIKey != nil || l.RequestID == "" || l.APIKeyID <= 0 {
			continue
		}
		refs[ref{l.UserID, l.APIKeyID, l.RequestID}] = i
		terms = append(terms, fmt.Sprintf("($%d::bigint,$%d::text)", len(args)+1, len(args)+2))
		args = append(args, l.APIKeyID, l.RequestID)
	}
	if len(terms) == 0 {
		return nil
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT user_id,api_key_id,billing_request_id,id FROM workbench_jobs
  WHERE (api_key_id,billing_request_id) IN (`+strings.Join(terms, ",")+")", args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key ref
		var jobID string
		if err := rows.Scan(&key.uid, &key.keyID, &key.requestID, &jobID); err != nil {
			return err
		}
		if i, ok := refs[key]; ok {
			logs[i].WorkbenchJobID = jobID
			logs[i].APIKey = &service.APIKey{ID: key.keyID, UserID: key.uid, Name: service.WorkbenchKeyName, Status: "disabled"}
		}
	}
	return rows.Err()
}

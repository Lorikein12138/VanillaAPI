package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Keep the billing link in the existing gateway transaction. A second request
// ID on the same job is a conflict and rolls back the whole charge. Retries of
// the same request ID are already handled by the gateway's deduplication table.
func settleWorkbench(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand) error {
	if cmd.WorkbenchJobID == "" {
		return nil
	}
	if cmd.WorkbenchUsage == nil || cmd.BillingType != service.BillingTypeBalance || cmd.SubscriptionID != nil || cmd.SubscriptionCost != 0 || cmd.BalanceCost < 0 {
		return service.ErrUsageBillingRequestConflict
	}
	// Positive debits already hold this lock. Free requests also serialize
	// with each other so two simultaneous completions cannot retain slot 11.
	if cmd.BalanceCost == 0 {
		var locked int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", cmd.UserID).Scan(&locked); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE workbench_jobs
    SET billing_status='settled',actual_cost=$1,billing_request_id=$2,updated_at=NOW()
    WHERE id=$3 AND user_id=$4 AND api_key_id=$5 AND dispatch_at IS NOT NULL AND billing_request_id IS NULL
      AND round($1::numeric,10)<=reservation_cost AND (estimated_cost=0 OR $1>0)
      AND deleted_at IS NULL AND expires_at>NOW() AND billing_status IN ('pending','unknown')
      AND (protocol IN ('ark_audio','ark_video','compatible_video','grok_video'))=$6`,
		cmd.BalanceCost, cmd.RequestID, cmd.WorkbenchJobID, cmd.UserID, cmd.APIKeyID, cmd.WorkbenchDelivery == nil)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return service.ErrUsageBillingRequestConflict
	}
	// Charge and usage are one durable operation. Never expose a paid job
	// without its receipt or overwrite an unrelated request on a conflict.
	entry := *cmd.WorkbenchUsage
	entry.UserID, entry.APIKeyID, entry.AccountID = cmd.UserID, cmd.APIKeyID, cmd.AccountID
	entry.RequestID, entry.ActualCost, entry.BillingType = cmd.RequestID, cmd.BalanceCost, cmd.BillingType
	entry.SubscriptionID = nil
	created, err := (&usageLogRepository{}).createSingle(ctx, tx, &entry)
	if err != nil {
		return err
	}
	if !created {
		return service.ErrUsageBillingRequestConflict
	}
	if d := cmd.WorkbenchDelivery; d != nil {
		if d.LeaseID == "" || d.Outcome.Status != "succeeded" || d.Outcome.NoCharge {
			return service.ErrUsageBillingRequestConflict
		}
		e := &service.WorkbenchExecution{UserID: cmd.UserID, LeaseID: d.LeaseID, WorkbenchJob: service.WorkbenchJob{ID: cmd.WorkbenchJobID}}
		err = finishWorkbenchInTx(ctx, tx, e, d.Outcome)
	} else {
		err = publishWorkbenchMedia(ctx, tx, cmd.UserID, cmd.WorkbenchJobID)
	}
	if err != nil {
		return err
	}
	return completeWorkbenchGeneration(ctx, tx, cmd.UserID, cmd.WorkbenchJobID)
}

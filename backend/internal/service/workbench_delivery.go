package service

import (
	"context"
	"time"
)

// WorkbenchDelivery travels only inside the gateway billing command. A
// synchronous result is committed under its job lease in the debit transaction.
type WorkbenchDelivery struct {
	LeaseID   string
	Outcome   WorkbenchOutcome
	jobID     string
	confirmed bool
}

type workbenchCollectorKey struct{}
type workbenchReceiptKey struct{}

type workbenchCollector struct {
	jobID   string
	leaseID string
	tasks   []workbenchUsageTask
}

type workbenchUsageTask struct {
	run     UsageRecordTask
	abandon func()
}

func (e *WorkbenchExecution) HasMediaLedger() bool {
	return e.Protocol == "ark_audio" || e.Protocol == "ark_video" || e.Protocol == "compatible_video" || e.Protocol == "grok_video"
}

// Asynchronous protocols already have their own durable task ledger. For
// synchronous responses the current worker owns the interval from forwarding
// to settlement, so a best-effort queue cannot discard a billable request.
func workbenchCapture(ctx context.Context, e *WorkbenchExecution) (context.Context, *workbenchCollector) {
	if e.Status != "running" || e.HasMediaLedger() {
		return ctx, nil
	}
	c := &workbenchCollector{jobID: e.ID, leaseID: e.LeaseID}
	return context.WithValue(ctx, workbenchCollectorKey{}, c), c
}

// CaptureWorkbenchUsage is called synchronously at the handler's original
// enqueue point. The wrapped closure owns the original inflight reservation.
func CaptureWorkbenchUsage(parent context.Context, task UsageRecordTask, abandon func()) bool {
	if parent == nil || task == nil {
		return false
	}
	c, _ := parent.Value(workbenchCollectorKey{}).(*workbenchCollector)
	if c == nil {
		return false
	}
	c.tasks = append(c.tasks, workbenchUsageTask{run: task, abandon: abandon})
	return true
}
func (c *workbenchCollector) release() {
	if c == nil {
		return
	}
	for _, task := range c.tasks {
		if task.abandon != nil {
			task.abandon()
		}
	}
	c.tasks = nil
}
func (c *workbenchCollector) settle(ctx context.Context, out WorkbenchOutcome) WorkbenchOutcome {
	// Only durable media protocols bypass the synchronous receipt.
	// Empty or duplicated tasks cannot establish that a delivery was paid.
	if c == nil {
		return out
	}
	// No usable output means there is no synchronous delivery to sell. Any
	// reservation is still released by the worker's defer.
	if out.Status != "succeeded" {
		out.NoCharge = true
		return out
	}
	if len(c.tasks) != 1 {
		return wbUnknown()
	}
	delivery := &WorkbenchDelivery{jobID: c.jobID, LeaseID: c.leaseID, Outcome: out}
	task := c.tasks[0]
	c.tasks = nil
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	task.run(context.WithValue(settleCtx, workbenchReceiptKey{}, delivery))
	if !delivery.confirmed {
		return wbUnknown()
	}
	out.saved = true
	return out
}
func workbenchDeliveryFrom(ctx context.Context, id string) *WorkbenchDelivery {
	if ctx == nil || id == "" {
		return nil
	}
	d, _ := ctx.Value(workbenchReceiptKey{}).(*WorkbenchDelivery)
	if d == nil || d.jobID != id {
		return nil
	}
	return d
}

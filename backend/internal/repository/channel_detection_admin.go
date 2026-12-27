package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	dbproxy "github.com/Wei-Shaw/sub2api/ent/proxy"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const channelDetectionReceiptsSetting = "channel_detection_confirmation_receipts"
const channelDetectionSuspensionReason = "channel_detection_admin_confirmation"
const automaticDetectionSuspensionReason = "channel_detection_missing_svg"

type channelDetectionReceipt struct {
	SampleID  string    `json:"sample_id"`
	ActorID   int64     `json:"actor_id"`
	Automatic bool      `json:"automatic,omitempty"`
	AccountID int64     `json:"account_id"`
	At        time.Time `json:"at"`
	Until     time.Time `json:"until"`
}

// ActiveSuspensions checks only the accounts named by outstanding rechecks.
func (r *channelDetectionCoordinator) ActiveSuspensions(ctx context.Context, ids []int64) (map[int64]time.Time, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, temp_unschedulable_protected_until FROM accounts
		WHERE id = ANY($1) AND deleted_at IS NULL AND temp_unschedulable_protected_until > clock_timestamp()
			AND temp_unschedulable_until >= temp_unschedulable_protected_until`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	active := make(map[int64]time.Time)
	for rows.Next() {
		var id int64
		var until time.Time
		if err := rows.Scan(&id, &until); err != nil {
			return nil, err
		}
		active[id] = until
	}
	return active, rows.Err()
}

func (r *channelDetectionCoordinator) ConfirmationScope(ctx context.Context, selection service.ChannelDetectionSelection, proof service.ChannelDetectionProof, config string) (*service.ChannelDetectionScope, error) {
	var now time.Time
	var receiptsJSON string
	var protected bool
	err := r.db.QueryRowContext(ctx, `
		SELECT clock_timestamp(), COALESCE((SELECT value FROM settings WHERE key = $1), '{}'),
			COALESCE((SELECT temp_unschedulable_protected_until > clock_timestamp() FROM accounts WHERE id = $2), false)
	`, channelDetectionReceiptsSetting, proof.AccountID).Scan(&now, &receiptsJSON, &protected)
	if err != nil {
		return nil, err
	}
	if protected || !freshDetectionProof(proof, now) {
		return nil, nil
	}
	receipts, err := decodeDetectionReceipts(receiptsJSON)
	if err != nil || receipts[selection.GroupID].SampleID == proof.SampleID {
		return nil, err
	}
	scope, err := detectionAccountScopeForConfirmation(ctx, r.accounts, selection, proof)
	if errors.Is(err, service.ErrDetectionChanged) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	plan, err := readDetectionConfirmationPlan(config)
	if err != nil {
		return nil, err
	}
	scope.SuspendMinutes = plan.minutes()
	scope.Version = detectionScopeVersion(scope.Version, plan)
	return scope, nil
}

type detectionConfirmationPlan struct {
	service.ChannelDetectionConfig
	Revision           string `json:"revision"`
	SuspensionRevision string `json:"suspension_revision"`
}

func readDetectionConfirmationPlan(raw string) (detectionConfirmationPlan, error) {
	var plan detectionConfirmationPlan
	if raw == "" {
		return plan, nil
	}
	err := json.Unmarshal([]byte(raw), &plan)
	if err == nil && (plan.minutes() < 1 || plan.minutes() > service.ChannelDetectionMaxSuspendMinutes) {
		err = service.ErrDetectionChanged
	}
	return plan, err
}

func (p detectionConfirmationPlan) minutes() int {
	if p.SuspendMinutes == nil {
		return service.ChannelDetectionDefaultSuspendMinutes
	}
	return *p.SuspendMinutes
}

func detectionScopeVersion(scope string, plan detectionConfirmationPlan) string {
	if plan.SuspensionRevision == "" && plan.minutes() == service.ChannelDetectionDefaultSuspendMinutes {
		return scope
	}
	digest := sha256.Sum256([]byte(scope + ":" + plan.SuspensionRevision + ":" + strconv.Itoa(plan.minutes())))
	return hex.EncodeToString(digest[:])
}

type detectionConfirmationSnapshot struct {
	PublicManualCompletedAt map[int64]time.Time                       `json:"public_manual_completed_at"`
	Feature                 string                                    `json:"feature"`
	Revision                string                                    `json:"revision"`
	Proofs                  map[int64]service.ChannelDetectionProof   `json:"proofs"`
	Samples                 map[int64]*service.ChannelDetectionSample `json:"samples"`
	NoSend                  map[int64]bool                            `json:"no_send"`
	Running                 map[int64]struct {
		Owner              string `json:"owner"`
		SampleID           string `json:"sample_id"`
		SuspensionRevision string `json:"suspension_revision"`
		GroupPlatform      string `json:"group_platform"`
	} `json:"running_by_group"`
}

func (r *channelDetectionCoordinator) Confirm(ctx context.Context, input service.ChannelDetectionConfirmationRequest) (service.ChannelDetectionConfirmation, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var receipt channelDetectionReceipt
	var err error
	for range 2 {
		receipt, err = r.confirmInTransaction(ctx, input)
		var pgErr *pq.Error
		if !errors.As(err, &pgErr) || (pgErr.Code != "40P01" && pgErr.Code != "40001") {
			break
		}
	}
	if err != nil {
		return service.ChannelDetectionConfirmation{}, err
	}
	return r.syncDetectionConfirmation(ctx, receipt), nil
}

func (r *channelDetectionCoordinator) syncDetectionConfirmation(ctx context.Context, receipt channelDetectionReceipt) service.ChannelDetectionConfirmation {
	accountSynced := r.accounts.syncSchedulerAccountSnapshotDetached(ctx, receipt.AccountID)
	cacheSynced := true
	if r.tempCache != nil {
		cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		cacheSynced = r.tempCache.DeleteTempUnsched(cacheCtx, receipt.AccountID) == nil
	}
	return service.ChannelDetectionConfirmation{Until: receipt.Until, SyncPending: !accountSynced || !cacheSynced}
}

func (r *channelDetectionCoordinator) confirmInTransaction(ctx context.Context, input service.ChannelDetectionConfirmationRequest) (channelDetectionReceipt, error) {
	var receipt channelDetectionReceipt
	tx, err := r.accounts.client.Tx(ctx)
	if err != nil {
		return receipt, err
	}
	defer func() { _ = tx.Rollback() }()
	ctx = dbent.NewTxContext(ctx, tx)
	client := tx.Client()
	_, ok, err := lockChannelDetectionState(ctx, client, 0, "", input.Guard)
	if err != nil {
		return receipt, err
	}
	if !ok {
		return receipt, service.ErrDetectionChanged
	}

	var latestJSON string
	if err := scanDetectionRow(ctx, client, `SELECT value FROM settings WHERE key = $1 FOR UPDATE`, []any{&latestJSON}, service.SettingKeyChannelDetectionLatest); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = service.ErrDetectionChanged
		}
		return receipt, err
	}
	var latest detectionConfirmationSnapshot
	if err := json.Unmarshal([]byte(latestJSON), &latest); err != nil {
		return receipt, err
	}
	groupID, proof := input.Selection.GroupID, input.Proof
	stored := latest.Proofs[groupID]
	// A different group can reserve or publish without replacing this sample.
	// The versioned proof of the selected group must still match in full.
	if latest.NoSend[groupID] || latest.Samples[groupID] == nil || !proof.Attributable() || !stored.Attributable() || proof.SampleID != stored.SampleID ||
		proof.Version != stored.Version || proof.AccountID != stored.AccountID || proof.Sends != stored.Sends ||
		proof.RouteFingerprint != stored.RouteFingerprint || !proof.CompletedAt.Equal(*stored.CompletedAt) {
		return receipt, service.ErrDetectionChanged
	}

	plan, err := readDetectionConfirmationPlan(input.Guard.Config)
	if err != nil {
		return receipt, err
	}
	receipt, err = r.applyDetectionConfirmation(ctx, client, input, latest, plan, time.Time{})
	if err != nil {
		return receipt, err
	}
	return receipt, tx.Commit()
}

func (r *channelDetectionCoordinator) applyDetectionConfirmation(ctx context.Context, client *dbent.Client, input service.ChannelDetectionConfirmationRequest, latest detectionConfirmationSnapshot, plan detectionConfirmationPlan, leaseDeadline time.Time) (channelDetectionReceipt, error) {
	automatic := !leaseDeadline.IsZero()
	var receipt channelDetectionReceipt
	if !plan.AllowsAccountSuspension() {
		return receipt, service.ErrDetectionChanged
	}
	groupID, proof := input.Selection.GroupID, input.Proof
	if _, err := client.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ($1, '{}', now()) ON CONFLICT (key) DO NOTHING`, channelDetectionReceiptsSetting); err != nil {
		return receipt, err
	}
	var receiptsJSON string
	var now time.Time
	if err := scanDetectionRow(ctx, client, `SELECT value, clock_timestamp() FROM settings WHERE key = $1 FOR UPDATE`, []any{&receiptsJSON, &now}, channelDetectionReceiptsSetting); err != nil {
		return receipt, err
	}
	if !freshDetectionProof(proof, now) {
		return receipt, service.ErrDetectionChanged
	}
	receipts, err := decodeDetectionReceipts(receiptsJSON)
	if err != nil {
		return receipt, err
	}
	if existing := receipts[groupID]; existing.SampleID == proof.SampleID {
		return existing, nil
	}

	// The settings lease serializes manual and automatic suspensions. Read
	// pricing and eligibility under the same transaction's membership locks.
	protectLast := plan.ProtectLastAccount != nil && *plan.ProtectLastAccount
	lockedGroups, err := lockDetectionMembershipGroups(ctx, client, proof.AccountID)
	if err != nil {
		return receipt, err
	}
	if !slices.Contains(lockedGroups, groupID) {
		return receipt, service.ErrDetectionChanged
	}
	var currentUntil, protection sql.NullTime
	err = scanDetectionRow(ctx, client, `
		SELECT temp_unschedulable_until, temp_unschedulable_protected_until
		FROM accounts WHERE id = $1 AND deleted_at IS NULL FOR UPDATE
	`, []any{&currentUntil, &protection}, proof.AccountID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = service.ErrDetectionChanged
		}
		return receipt, err
	}
	if err := lockDetectionMemberships(ctx, client, proof.AccountID); err != nil {
		return receipt, err
	}
	accounts := r.accounts.accountTransactionScope(ctx)
	account, err := client.Account.Query().Where(dbaccount.IDEQ(proof.AccountID)).Only(ctx)
	if err != nil {
		return receipt, err
	}
	if account.ProxyID != nil {
		_, err := client.Proxy.Query().Where(dbproxy.IDEQ(*account.ProxyID)).ForShare().Only(ctx)
		if dbent.IsNotFound(err) {
			return receipt, service.ErrDetectionChanged
		}
		if err != nil {
			return receipt, err
		}
	}
	scope, err := detectionAccountScopeForConfirmation(ctx, accounts, input.Selection, proof)
	if err != nil {
		return receipt, err
	}
	if (!automatic && detectionScopeVersion(scope.Version, plan) != input.ScopeVersion) || len(scope.Groups) != len(lockedGroups) {
		return receipt, service.ErrDetectionScopeChanged
	}
	for i, group := range scope.Groups {
		if group.ID != lockedGroups[i] {
			return receipt, service.ErrDetectionScopeChanged
		}
	}
	groups := &groupRepository{client: client, sql: client}
	group, err := groups.GetByIDLite(ctx, groupID)
	if errors.Is(err, service.ErrGroupNotFound) {
		return receipt, service.ErrDetectionChanged
	}
	if err != nil {
		return receipt, err
	}
	if !group.IsActive() || group.ClaudeCodeOnly || group.Platform != input.GroupPlatform {
		return receipt, service.ErrDetectionChanged
	}
	members, err := accounts.ListAllByGroup(ctx, groupID)
	if err != nil {
		return receipt, err
	}
	if !slices.Contains(service.ResolveEffectiveGroupModelAllowlist(group.ModelAllowlist, members).Models, input.Selection.Model) {
		return receipt, service.ErrDetectionChanged
	}
	// Freeze the deadline used for both peak-window checks and the final
	// write. Lock waits must not extend the suspension into an unchecked rate.
	pricingAt := now
	until := pricingAt.Add(time.Duration(plan.minutes()) * time.Minute)
	if currentUntil.Valid && currentUntil.Time.After(until) {
		if automatic {
			return receipt, service.ErrDetectionProtected
		}
		until = currentUntil.Time
	}
	// Only a newly suspended, manually marked sample can bypass an existing
	// public cooldown. The receipt replay path above never grants another turn.
	cooldownEnd := plan.PublicCooldownEnd(latest.PublicManualCompletedAt[groupID])
	grant := !automatic && input.ActorID > 0 && plan.Enabled && plan.PublicManualEnabled != nil && *plan.PublicManualEnabled &&
		cooldownEnd.After(now) && latest.Samples[groupID].ManuallyDowngraded() && latest.Running[groupID].Owner == "" &&
		(!currentUntil.Valid || !currentUntil.Time.After(now))
	if protectLast || grant {
		var thresholds string
		err := scanDetectionRow(ctx, client, `SELECT value FROM settings WHERE key = $1 FOR SHARE`, []any{&thresholds}, service.SettingKeyAccountSchedulingThresholds)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return receipt, err
		}
		var affectedGroups []*service.Group
		var profitGroupIDs []int64
		lockedCandidates := make(map[int64][]int64)
		for _, id := range lockedGroups {
			if !protectLast && id != groupID {
				continue
			}
			affected := group
			if id != groupID {
				affected, err = groups.GetByIDLite(ctx, id)
				if err != nil {
					return receipt, err
				}
			}
			if !affected.IsActive() {
				continue
			}
			// Scoped admin edits lock accounts before acquiring a shared group
			// lock. Lock all candidates before upgrading any group lock.
			lockedCandidates[id], err = lockDetectionAlternativeAccounts(ctx, client, id, proof.AccountID)
			if err != nil {
				return receipt, err
			}
			affectedGroups = append(affectedGroups, affected)
			if protectLast && affected.ProfitControlEnabled {
				profitGroupIDs = append(profitGroupIDs, id)
			}
		}
		pricing, err := lockDetectionPricing(ctx, client, profitGroupIDs)
		if err != nil {
			return receipt, err
		}
		for _, affected := range affectedGroups {
			id := affected.ID
			candidates, err := accounts.ListSchedulableByGroupID(ctx, id)
			if err != nil {
				return receipt, err
			}
			model := ""
			for _, selection := range plan.Groups {
				if selection.GroupID == id {
					model = selection.Model
					break
				}
			}
			if id == groupID {
				model = input.Selection.Model
			}
			models := []string{model}
			if model == "" {
				if allowed := service.ResolveEffectiveGroupModelAllowlist(affected.ModelAllowlist, candidates).Models; len(allowed) > 0 {
					models = allowed
				}
			}
			hasAlternative := func(requested []string, prices *service.DetectionProfitPricing, deadline time.Time) bool {
				limit, ok := service.DetectionAlternativeProfitLimit(affected, account.RateMultiplier, prices, pricingAt, deadline)
				if !ok {
					return false
				}
				return slices.ContainsFunc(candidates, func(candidate service.Account) bool {
					return slices.Contains(lockedCandidates[id], candidate.ID) && slices.ContainsFunc(requested, func(requestedModel string) bool {
						return service.DetectionAlternativeAccountAvailable(ctx, &candidate, requestedModel, affected, account.Platform, limit, thresholds)
					})
				})
			}
			// The safety policy still checks the original model in every group.
			// Only recheck eligibility follows the explicit Responses rewrite.
			if protectLast && !hasAlternative(models, pricing, until) {
				return receipt, service.ErrDetectionLastAccount
			}
			if grant && id == groupID {
				if affected.Platform == service.PlatformComposite {
					routed, err := service.DetectionRecheckModel(ctx, NewCompositeModelRouteRepository(client), id, model, account.Platform)
					if err != nil {
						return receipt, err
					}
					model = routed
				}
				grant = model != "" && hasAlternative([]string{model}, nil, time.Time{})
			}
		}
	}
	if err := scanDetectionRow(ctx, client, `SELECT clock_timestamp()`, []any{&now}); err != nil {
		return receipt, err
	}
	if !freshDetectionProof(proof, now) {
		return receipt, service.ErrDetectionChanged
	}
	if automatic && !leaseDeadline.After(now) {
		return receipt, service.ErrDetectionChanged
	}
	if protection.Valid && protection.Time.After(now) {
		return receipt, service.ErrDetectionProtected
	}

	reason := channelDetectionSuspensionReason
	if automatic {
		reason = automaticDetectionSuspensionReason
	}
	changed, err := setTempUnschedulable(ctx, client, proof.AccountID, until, reason)
	if err != nil {
		return receipt, err
	}
	if _, err := client.ExecContext(ctx, `
		UPDATE accounts SET temp_unschedulable_protected_until = $1,
			temp_unschedulable_revision = temp_unschedulable_revision + 1,
			updated_at = GREATEST(clock_timestamp(), updated_at + interval '1 microsecond') WHERE id = $2
	`, until, proof.AccountID); err != nil {
		return receipt, err
	}
	// The protection itself changes the scheduler projection even when the
	// existing suspension deadline is already longer.
	if err := enqueueTempUnschedulable(ctx, client, proof.AccountID); err != nil {
		return receipt, err
	}
	if grant && changed && cooldownEnd.After(now) && (!group.ProfitControlEnabled || group.PeakMultiplierAt(pricingAt) == group.PeakMultiplierAt(now)) {
		if _, err := client.ExecContext(ctx, `UPDATE settings SET value=jsonb_set(value::jsonb,
			ARRAY['proofs', $1::text, 'recheck_until'], to_jsonb($2::timestamptz))::text, updated_at = clock_timestamp()
			WHERE key = $3`, groupID, until, service.SettingKeyChannelDetectionLatest); err != nil {
			return receipt, err
		}
	}
	receipt = channelDetectionReceipt{SampleID: proof.SampleID, ActorID: input.ActorID, Automatic: automatic, AccountID: proof.AccountID, At: now, Until: until}
	for id, old := range receipts {
		if latest.Proofs[id].SampleID != old.SampleID {
			delete(receipts, id)
		}
	}
	receipts[groupID] = receipt
	encoded, err := json.Marshal(receipts)
	if err != nil {
		return receipt, err
	}
	if _, err := client.ExecContext(ctx, `UPDATE settings SET value = $1, updated_at = clock_timestamp() WHERE key = $2`, string(encoded), channelDetectionReceiptsSetting); err != nil {
		return receipt, err
	}
	return receipt, nil
}

func freshDetectionProof(proof service.ChannelDetectionProof, now time.Time) bool {
	return proof.Attributable() && !proof.CompletedAt.After(now) && now.Sub(*proof.CompletedAt) < 24*time.Hour
}

func decodeDetectionReceipts(raw string) (map[int64]channelDetectionReceipt, error) {
	result := make(map[int64]channelDetectionReceipt)
	err := json.Unmarshal([]byte(raw), &result)
	return result, err
}

func lockDetectionMembershipGroups(ctx context.Context, client *dbent.Client, accountID int64) ([]int64, error) {
	rows, err := client.QueryContext(ctx, `
		SELECT g.id FROM groups AS g JOIN account_groups AS ag ON ag.group_id = g.id
		WHERE ag.account_id = $1 AND g.deleted_at IS NULL
		ORDER BY g.id FOR SHARE OF g`, accountID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func lockDetectionPricing(ctx context.Context, client *dbent.Client, groupIDs []int64) (*service.DetectionProfitPricing, error) {
	if len(groupIDs) == 0 {
		return nil, nil
	}
	// Walk Claude fallbacks backwards, then add one invalid-request hop:
	// only the original API key's group can initiate that retry. UNION stops
	// legacy cycles. An inactive intermediate may still lead to a live entry.
	// Rate upserts acquire FOR SHARE via lockLiveGroups, so upgrade in ID
	// order before reading overrides in a fresh statement snapshot. BindGroups
	// may already hold that share lock while waiting for our membership rows.
	// Skip contested locks and reject the entire snapshot if any row is missing.
	rows, err := client.QueryContext(ctx, `
		WITH RECURSIVE claude_routes(destination, source) AS (
			SELECT id, id FROM groups WHERE id = ANY($1)
			UNION
			SELECT r.destination, g.id FROM claude_routes r JOIN groups g ON g.fallback_group_id = r.source
			WHERE g.deleted_at IS NULL AND g.claude_code_only
		), routes(destination, source) AS (
			SELECT destination, source FROM claude_routes
			UNION
			SELECT r.destination, g.id FROM claude_routes r JOIN groups g ON g.fallback_group_id_on_invalid_request = r.source
			WHERE g.deleted_at IS NULL
		)
		SELECT r.destination, g.id, g.status, g.rate_multiplier, g.subscription_type,
			g.peak_rate_enabled, g.peak_start, g.peak_end, g.peak_rate_multiplier,
			(SELECT count(*) FROM routes)
		FROM routes r JOIN groups g ON g.id = r.source
		ORDER BY g.id FOR NO KEY UPDATE OF g SKIP LOCKED`, pq.Array(groupIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	pricing := &service.DetectionProfitPricing{FallbackSources: make(map[int64][]*service.Group)}
	var billingIDs []int64
	var locked, expected int
	for rows.Next() {
		var id int64
		var billing service.Group
		if err := rows.Scan(&id, &billing.ID, &billing.Status, &billing.RateMultiplier, &billing.SubscriptionType,
			&billing.PeakRateEnabled, &billing.PeakStart, &billing.PeakEnd, &billing.PeakRateMultiplier, &expected); err != nil {
			return nil, err
		}
		locked++
		if !billing.IsActive() {
			continue
		}
		if billing.ID != id {
			pricing.FallbackSources[id] = append(pricing.FallbackSources[id], &billing)
		}
		billingIDs = append(billingIDs, billing.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if locked == 0 || locked != expected {
		return nil, service.ErrDetectionChanged
	}
	pricing.UserRates, err = detectionUserRates(ctx, client, slices.Compact(billingIDs))
	return pricing, err
}

func detectionUserRates(ctx context.Context, client *dbent.Client, groupIDs []int64) (map[int64][]float64, error) {
	rows, err := client.QueryContext(ctx, `
		SELECT DISTINCT r.group_id, r.rate_multiplier
		FROM user_group_rate_multipliers r JOIN users u ON u.id = r.user_id
		WHERE r.group_id = ANY($1) AND r.rate_multiplier IS NOT NULL
			AND u.deleted_at IS NULL AND u.status = $2`, pq.Array(groupIDs), service.StatusActive)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	rates := make(map[int64][]float64)
	for rows.Next() {
		var id int64
		var rate float64
		if err := rows.Scan(&id, &rate); err != nil {
			return nil, err
		}
		rates[id] = append(rates[id], rate)
	}
	return rates, rows.Err()
}

func lockDetectionMemberships(ctx context.Context, client *dbent.Client, accountID int64) error {
	rows, err := client.QueryContext(ctx, `
		SELECT group_id FROM account_groups WHERE account_id = $1
		ORDER BY group_id FOR SHARE`, accountID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		// Drain the result so the database has acquired all row locks.
	}
	return rows.Err()
}

func lockDetectionAlternativeAccounts(ctx context.Context, client *dbent.Client, groupID, targetID int64) ([]int64, error) {
	rows, err := client.QueryContext(ctx, `
		SELECT a.id FROM accounts AS a JOIN account_groups AS ag ON ag.account_id = a.id
		WHERE ag.group_id = $1 AND a.id <> $2 AND a.deleted_at IS NULL
		ORDER BY a.id FOR SHARE OF a, ag`, groupID, targetID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func detectionAccountScopeForConfirmation(ctx context.Context, accounts *accountRepository, selection service.ChannelDetectionSelection, proof service.ChannelDetectionProof) (*service.ChannelDetectionScope, error) {
	account, err := accounts.GetByID(ctx, proof.AccountID)
	if errors.Is(err, service.ErrAccountNotFound) {
		return nil, service.ErrDetectionChanged
	}
	if err != nil {
		return nil, err
	}
	if !service.DetectionAccountMatchesProof(account, proof) || !slices.Contains(account.GroupIDs, selection.GroupID) {
		return nil, service.ErrDetectionChanged
	}
	hasShadow, err := accounts.client.Account.Query().
		Where(dbaccount.ParentAccountIDEQ(account.ID), dbaccount.DeletedAtIsNil()).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if hasShadow {
		return nil, service.ErrDetectionChanged
	}
	scope := &service.ChannelDetectionScope{AccountName: account.Name, Groups: make([]service.ChannelDetectionImpactGroup, 0, len(account.Groups))}
	for _, group := range account.Groups {
		scope.Groups = append(scope.Groups, service.ChannelDetectionImpactGroup{ID: group.ID, Name: group.Name})
	}
	slices.SortFunc(scope.Groups, func(a, b service.ChannelDetectionImpactGroup) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		default:
			return 0
		}
	})
	encoded, err := json.Marshal(scope)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	scope.Version = hex.EncodeToString(digest[:])
	return scope, nil
}

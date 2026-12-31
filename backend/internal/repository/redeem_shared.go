package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/ent/redeemcode"
	"github.com/Wei-Shaw/sub2api/ent/redeemcodeusage"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func redeemedBy(userID int64) predicate.RedeemCode {
	return redeemcode.Or(redeemcode.UsedByEQ(userID), redeemcode.HasUsagesWith(redeemcodeusage.UserIDEQ(userID)))
}

// ClaimBalanceCode 要求外层事务同时负责用户余额更新，任一步骤失败都要回滚。
// 在 PostgreSQL 上 UPDATE 获取行锁，等待后重新检查可用名额；唯一索引禁止同一账号重复领取。
func (r *redeemCodeRepository) ClaimBalanceCode(ctx context.Context, code *service.RedeemCode, userID int64) error {
	tx := dbent.TxFromContext(ctx)
	if tx == nil {
		return errors.New("shared balance redemption requires a transaction")
	}
	if code.Type != service.RedeemTypeBalance || code.MaxUses <= 0 || code.Value <= 0 || code.InternalCredit {
		return service.ErrRedeemCodeInvalidCustom
	}
	now := time.Now().UTC()
	current, err := tx.RedeemCode.UpdateOneID(code.ID).
		Where(redeemcode.TypeEQ(service.RedeemTypeBalance), redeemcode.ValueEQ(code.Value), redeemcode.MaxUsesEQ(code.MaxUses),
			redeemcode.InternalCreditEQ(false), redeemcode.UsedCountLT(code.MaxUses), redeemcode.StatusEQ(service.StatusUnused),
			redeemcode.Or(redeemcode.ExpiresAtIsNil(), redeemcode.ExpiresAtGT(now))).
		AddUsedCount(1).SetUsedAt(now).Save(ctx)
	if dbent.IsNotFound(err) {
		latest, readErr := tx.RedeemCode.Get(ctx, code.ID)
		if dbent.IsNotFound(readErr) {
			return service.ErrRedeemCodeNotFound
		}
		if readErr != nil {
			return readErr
		}
		if latest.UsedCount >= latest.MaxUses {
			return service.ErrRedeemCodeExhausted
		}
		if redeemCodeEntityToService(latest).IsExpired() {
			return service.ErrRedeemCodeExpired
		}
		return service.ErrRedeemCodeUsed
	}
	if err != nil {
		return fmt.Errorf("reserve shared balance code slot: %w", err)
	}
	err = tx.RedeemCodeUsage.Create().SetRedeemCodeID(code.ID).SetUserID(userID).SetValue(current.Value).SetUsedAt(now).Exec(ctx)
	if err != nil {
		return translatePersistenceError(err, nil, service.ErrRedeemCodeClaimed)
	}
	if current.UsedCount == current.MaxUses {
		if err := tx.RedeemCode.UpdateOneID(code.ID).SetStatus(service.StatusUsed).Exec(ctx); err != nil {
			return err
		}
	}
	code.UsedAt, code.UsedBy, code.Status, code.UsedCount = &now, &userID, service.StatusUsed, current.UsedCount
	return nil
}

func (r *redeemCodeRepository) ListUsages(ctx context.Context, id int64, params pagination.PaginationParams) ([]service.RedeemCodeUsage, *pagination.PaginationResult, error) {
	code, err := r.GetByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if code.MaxUses <= 0 || code.InternalCredit {
		return nil, nil, service.ErrRedeemCodeNotFound
	}
	q := r.client.RedeemCodeUsage.Query().Where(redeemcodeusage.RedeemCodeIDEQ(id))
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, nil, err
	}
	usages, err := q.WithUser(func(q *dbent.UserQuery) { q.Select(user.FieldID, user.FieldEmail) }).
		Order(dbent.Desc(redeemcodeusage.FieldUsedAt), dbent.Desc(redeemcodeusage.FieldID)).
		Offset(params.Offset()).Limit(params.Limit()).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	items := make([]service.RedeemCodeUsage, 0, len(usages))
	for _, u := range usages {
		item := service.RedeemCodeUsage{ID: u.ID, UserID: u.UserID, Value: u.Value, UsedAt: u.UsedAt}
		if u.Edges.User != nil {
			item.UserEmail = u.Edges.User.Email
		}
		items = append(items, item)
	}
	return items, paginationResultFromTotal(int64(total), params), nil
}

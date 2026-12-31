package repository

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestRedeemHistoryExcludesInternalCreditsBeforePaging(t *testing.T) {
	ctx := context.Background()
	_, client := newUserEntRepo(t)
	repo := &redeemCodeRepository{client: client}
	user, err := client.User.Create().SetEmail("claims@example.org").SetPasswordHash("demo").Save(ctx)
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Second)
	for i, row := range []struct{ code, kind string }{
		{"REAL", "balance"}, {"USER-SUB", "subscription"}, {"PAY-912-4567", "balance"},
		{"ADMIN", "admin_balance"}, {"ADMIN-C", "admin_concurrency"},
	} {
		_, err = client.RedeemCode.Create().SetCode(row.code).SetType(row.kind).SetInternalCredit(i >= 2).SetValue(4).
			SetStatus(service.StatusUsed).SetUsedBy(user.ID).SetUsedAt(now.Add(time.Duration(i) * time.Minute)).Save(ctx)
		require.NoError(t, err)
	}
	p := pagination.PaginationParams{Page: 1, PageSize: 1}
	visible, result, err := repo.ListWithFilters(ctx, p, "", "", "")
	require.NoError(t, err)
	require.Equal(t, int64(2), result.Total)
	require.Equal(t, "USER-SUB", visible[0].Code)
	legacy, err := repo.ListByUser(ctx, user.ID, 25)
	require.NoError(t, err)
	require.Len(t, legacy, 2)
	require.Equal(t, "USER-SUB", legacy[0].Code)
	p.Page = 2
	only, page, err := repo.ListUserRedemptions(ctx, user.ID, p)
	require.NoError(t, err)
	require.Equal(t, int64(2), page.Total)
	require.Equal(t, "REAL", only[0].Code)
	p.Page = 1
	balance, _, err := repo.ListByUserPaginated(ctx, user.ID, p, "")
	require.NoError(t, err)
	require.Equal(t, "ADMIN-C", balance[0].Code)
	sum, err := repo.SumPositiveBalanceByUser(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, 12.0, sum)
	_, result, err = repo.ListWithFilters(ctx, p, "", "", "PAY-")
	require.NoError(t, err)
	require.Zero(t, result.Total)
}

type failSharedCreditUser struct{ service.UserRepository }

func (failSharedCreditUser) UpdateBalance(context.Context, int64, float64) error {
	return errors.New("injected credit failure")
}

func TestSharedBalanceRedemption(t *testing.T) {
	ctx := context.Background()
	users, client := newUserEntRepo(t)
	repo := &redeemCodeRepository{client: client}
	makeUser := func(email string) int64 {
		u, err := client.User.Create().SetEmail(email).SetPasswordHash("demo").SetBalance(0).Save(ctx)
		require.NoError(t, err)
		return u.ID
	}
	first, second, third := makeUser("first@example.com"), makeUser("second@example.com"), makeUser("third@example.com")
	svc := service.NewRedeemService(repo, users, nil, nil, nil, client, nil, nil)
	code := &service.RedeemCode{Code: "新年快乐", Type: service.RedeemTypeBalance, Value: 8.88, Status: service.StatusUnused, MaxUses: 2}
	require.NoError(t, repo.Create(ctx, code))
	fail := service.NewRedeemService(repo, failSharedCreditUser{users}, nil, nil, nil, client, nil, nil)
	_, err := fail.Redeem(ctx, first, code.Code)
	require.ErrorContains(t, err, "injected credit failure")
	require.Zero(t, client.RedeemCode.GetX(ctx, code.ID).UsedCount)
	require.Zero(t, client.RedeemCodeUsage.Query().CountX(ctx))
	require.Zero(t, client.User.GetX(ctx, first).Balance)
	_, err = svc.RedeemForAdminFulfillment(ctx, first, code.Code)
	require.ErrorIs(t, err, service.ErrRedeemCodeConflict)
	receipt, err := svc.Redeem(ctx, first, code.Code)
	require.NoError(t, err)
	require.Equal(t, first, *receipt.UsedBy)
	require.NotNil(t, receipt.UsedAt)
	require.Equal(t, 8.88, client.User.GetX(ctx, first).Balance)
	require.Equal(t, 1, client.RedeemCode.GetX(ctx, code.ID).UsedCount)
	require.Equal(t, service.StatusUnused, client.RedeemCode.GetX(ctx, code.ID).Status)
	_, err = svc.Redeem(ctx, first, code.Code)
	require.ErrorIs(t, err, service.ErrRedeemCodeClaimed)
	require.Equal(t, 1, client.RedeemCode.GetX(ctx, code.ID).UsedCount)
	require.ErrorIs(t, repo.Delete(ctx, code.ID), service.ErrRedeemCodeHasClaims)
	setStatus := func(status string) error {
		_, err := repo.BatchUpdate(ctx, []int64{code.ID}, service.RedeemCodeBatchUpdateFields{Status: &status})
		return err
	}
	require.NoError(t, setStatus(service.StatusDisabled))
	_, err = svc.Redeem(ctx, second, code.Code)
	require.ErrorIs(t, err, service.ErrRedeemCodeUsed)
	require.NoError(t, setStatus(service.StatusUnused))
	_, err = svc.Redeem(ctx, second, code.Code)
	require.NoError(t, err)
	_, err = svc.Redeem(ctx, third, code.Code)
	require.ErrorIs(t, err, service.ErrRedeemCodeExhausted)
	require.Equal(t, service.StatusUsed, client.RedeemCode.GetX(ctx, code.ID).Status)
	require.Equal(t, 2, client.RedeemCode.GetX(ctx, code.ID).UsedCount)
	require.Equal(t, 8.88, client.User.GetX(ctx, first).Balance)
	require.Equal(t, 8.88, client.User.GetX(ctx, second).Balance)
	require.Zero(t, client.User.GetX(ctx, third).Balance)
	p := pagination.PaginationParams{Page: 1, PageSize: 1}
	recipients, total, err := repo.ListUsages(ctx, code.ID, p)
	require.NoError(t, err)
	require.Equal(t, int64(2), total.Total)
	require.Len(t, recipients, 1)
	require.Equal(t, "second@example.com", recipients[0].UserEmail)
	for _, id := range []int64{first, second} {
		hist, page, err := repo.ListUserRedemptions(ctx, id, p)
		require.NoError(t, err)
		require.Equal(t, int64(1), page.Total)
		require.Len(t, hist, 1)
		require.Equal(t, id, *hist[0].UsedBy)
		require.Equal(t, service.StatusUsed, hist[0].Status)
		require.Equal(t, code.Code, hist[0].Code)
		require.Nil(t, hist[0].User)
		if id == first {
			require.True(t, hist[0].UsedAt.Equal(*receipt.UsedAt))
		}
		sum, err := repo.SumPositiveBalanceByUser(ctx, id)
		require.NoError(t, err)
		require.Equal(t, 8.88, sum)
	}
	items, err := repo.ListByUser(ctx, third, 10)
	require.NoError(t, err)
	require.Empty(t, items)
	require.ErrorIs(t, setStatus(service.StatusUnused), service.ErrRedeemCodeUsed)
}

func TestSharedBalanceRedemptionGuards(t *testing.T) {
	ctx := context.Background()
	users, client := newUserEntRepo(t)
	r := &redeemCodeRepository{client: client}
	svc := service.NewRedeemService(r, users, nil, nil, nil, client, nil, nil)
	u := client.User.Create().SetEmail("limited@example.com").SetPasswordHash("demo").SetBalance(0).SaveX(ctx)
	claims := &service.RedeemCode{Code: strings.Repeat("新", 32), Type: service.RedeemTypeBalance, Status: service.StatusUnused, Value: 8.88, MaxUses: 1}
	require.NoError(t, r.Create(ctx, claims))
	require.ErrorIs(t, r.Create(ctx, claims), service.ErrRedeemCodeConflict)
	require.ErrorIs(t, r.Use(ctx, claims.ID, u.ID), service.ErrRedeemCodeUsed)
	past := time.Now().Add(-time.Hour)
	client.RedeemCode.UpdateOneID(claims.ID).SetExpiresAt(past).ExecX(ctx)
	_, err := svc.Redeem(ctx, u.ID, claims.Code)
	require.ErrorIs(t, err, service.ErrRedeemCodeExpired)
	client.RedeemCode.UpdateOneID(claims.ID).ClearExpiresAt().ExecX(ctx)
	_, err = svc.Redeem(ctx, u.ID, claims.Code)
	require.NoError(t, err)
	require.ErrorIs(t, r.Delete(ctx, claims.ID), service.ErrRedeemCodeHasClaims)

	one := &service.RedeemCode{Code: "RANDOM", Type: service.RedeemTypeBalance, Status: service.StatusUnused, Value: 2}
	require.NoError(t, r.Create(ctx, one))
	_, err = svc.Redeem(ctx, u.ID, one.Code)
	require.NoError(t, err)
	require.ErrorIs(t, r.Delete(ctx, one.ID), service.ErrRedeemCodeHasClaims)
	_, err = svc.Redeem(ctx, u.ID, one.Code)
	require.ErrorIs(t, err, service.ErrRedeemCodeUsed)
	payment := &service.RedeemCode{Code: "PAY-90-500", InternalCredit: true, Type: service.RedeemTypeBalance, Status: service.StatusUnused, Value: 10}
	require.NoError(t, r.Create(ctx, payment))
	_, err = svc.Redeem(ctx, u.ID, payment.Code)
	require.ErrorIs(t, err, service.ErrRedeemCodeNotFound)
	require.Error(t, r.Delete(ctx, payment.ID))
	require.Equal(t, 10.88, client.User.GetX(ctx, u.ID).Balance)
	require.Equal(t, 1, client.RedeemCodeUsage.Query().CountX(ctx))
}

func TestSharedBalanceHistoryUsesOwnTimeAcrossPages(t *testing.T) {
	ctx := context.Background()
	_, client := newUserEntRepo(t)
	repo := &redeemCodeRepository{client: client}
	a := client.User.Create().SetEmail("a@example.org").SetPasswordHash("demo").SaveX(ctx)
	b := client.User.Create().SetEmail("b@example.org").SetPasswordHash("demo").SaveX(ctx)
	now := time.Now().UTC().Truncate(time.Second)
	shared := client.RedeemCode.Create().SetType("balance").SetValue(5).SetCode("共享").SetStatus(service.StatusDisabled).SetMaxUses(4).SetUsedCount(2).SetUsedAt(now).SaveX(ctx)
	earlier := now.Add(-time.Hour)
	client.RedeemCodeUsage.Create().SetRedeemCodeID(shared.ID).SetUserID(a.ID).SetUsedAt(earlier).SetValue(5).ExecX(ctx)
	client.RedeemCodeUsage.Create().SetRedeemCodeID(shared.ID).SetUserID(b.ID).SetUsedAt(now).SetValue(5).ExecX(ctx)
	client.RedeemCode.Create().SetCode("SINGLE").SetType("balance").SetValue(3).SetUsedBy(a.ID).SetUsedAt(now.Add(-time.Minute)).SetStatus(service.StatusUsed).ExecX(ctx)
	p := pagination.PaginationParams{Page: 1, PageSize: 1}
	first, p1, err := repo.ListUserRedemptions(ctx, a.ID, p)
	require.NoError(t, err)
	require.Equal(t, int64(2), p1.Total)
	require.Equal(t, "SINGLE", first[0].Code)
	p.Page = 2
	second, _, err := repo.ListUserRedemptions(ctx, a.ID, p)
	require.NoError(t, err)
	require.Equal(t, "共享", second[0].Code)
	require.Equal(t, a.ID, *second[0].UsedBy)
	require.True(t, earlier.Equal(*second[0].UsedAt))
	require.Equal(t, service.StatusUsed, second[0].Status)
	p.Page = 1
	_, total, err := repo.ListWithFilters(ctx, p, "", "", "b@example.org")
	require.NoError(t, err)
	require.Equal(t, int64(1), total.Total)
}

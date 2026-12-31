//go:build unit

package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

type sharedCodeCapture struct {
	redeemRepoStub
	saved []RedeemCode
}

func (repo *sharedCodeCapture) Create(_ context.Context, c *RedeemCode) error {
	repo.saved = append(repo.saved, *c)
	return nil
}

func TestGenerateCustomBalanceCode(t *testing.T) {
	repo := &sharedCodeCapture{}
	svc := &adminServiceImpl{redeemCodeRepo: repo}
	ctx := context.Background()
	expires := time.Now().Add(time.Hour)
	input := GenerateRedeemCodesInput{Code: "  新年快乐_2027  ", Count: 1, Type: RedeemTypeBalance, Value: 8.88, MaxUses: new(10), ExpiresAt: &expires}
	items, err := svc.GenerateRedeemCodes(ctx, &input)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "新年快乐_2027", items[0].Code)
	require.Equal(t, 10, items[0].MaxUses)
	require.Equal(t, 8.88, items[0].Value)
	require.Equal(t, &expires, items[0].ExpiresAt)
	for _, bad := range []func(*GenerateRedeemCodesInput){
		func(c *GenerateRedeemCodesInput) { c.Code = "" },
		func(c *GenerateRedeemCodesInput) { c.Code = "  " },
		func(c *GenerateRedeemCodesInput) { c.Code = "pAy-1-123" },
		func(c *GenerateRedeemCodesInput) { c.Code = strings.Repeat("码", 33) },
		func(c *GenerateRedeemCodesInput) { c.Code = "新年 快 乐" },
		func(c *GenerateRedeemCodesInput) { c.Type = RedeemTypeSubscription },
		func(c *GenerateRedeemCodesInput) { c.Type = RedeemTypeConcurrency },
		func(c *GenerateRedeemCodesInput) { c.Count = 2 },
		func(c *GenerateRedeemCodesInput) { c.Value = 0 },
		func(c *GenerateRedeemCodesInput) { c.Value = -1 },
		func(c *GenerateRedeemCodesInput) { c.MaxUses = new(0) },
		func(c *GenerateRedeemCodesInput) { c.MaxUses = new(100001) },
		func(c *GenerateRedeemCodesInput) { c.GroupID = new(int64(8)) },
	} {
		modified := input
		bad(&modified)
		_, err = svc.GenerateRedeemCodes(ctx, &modified)
		require.ErrorIs(t, err, ErrRedeemCodeInvalidCustom)
	}
	require.Len(t, repo.saved, 1)
	input.MaxUses = nil
	items, err = svc.GenerateRedeemCodes(ctx, &input)
	require.NoError(t, err)
	require.Equal(t, 1, items[0].MaxUses)
	input.Code = ""
	input.Count = 2
	items, err = svc.GenerateRedeemCodes(ctx, &input)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.NotEqual(t, items[0].Code, items[1].Code)
	require.Zero(t, items[0].MaxUses)
}

func TestCustomBalanceCodeNeverFulfillsPayment(t *testing.T) {
	code := &RedeemCode{Code: "团圆", Type: RedeemTypeBalance, Value: 8.88, MaxUses: 1, Status: StatusUnused}
	order := &dbent.PaymentOrder{RechargeCode: code.Code, Amount: code.Value}
	require.Error(t, validatePaymentRedeemCode(order, code))
	code.Status = StatusUsed
	code.UsedBy = new(order.UserID)
	require.Error(t, validatePaymentRedeemCode(order, code))
}

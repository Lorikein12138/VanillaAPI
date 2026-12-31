//go:build integration

package repository

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/redeemcodeusage"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedBalanceConcurrentRedemption(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	users := NewUserRepository(client, integrationDB)
	repo := &redeemCodeRepository{client: client}
	svc := service.NewRedeemService(repo, users, nil, nil, nil, client, nil, nil)
	code := &service.RedeemCode{Code: fmt.Sprintf("BUDGET-%d", time.Now().UnixNano()), Type: service.RedeemTypeBalance, Status: service.StatusUnused, Value: 8.88, MaxUses: 10}
	require.NoError(t, repo.Create(ctx, code))
	ids := make([]int64, 18)
	t.Cleanup(func() {
		_, err := client.RedeemCodeUsage.Delete().Where(redeemcodeusage.RedeemCodeIDEQ(code.ID)).Exec(ctx)
		require.NoError(t, err)
		require.NoError(t, client.RedeemCode.DeleteOneID(code.ID).Exec(ctx))
		_, err = client.User.Delete().Where(user.IDIn(ids...)).Exec(ctx)
		require.NoError(t, err)
	})
	for i := range ids {
		ids[i] = client.User.Create().SetEmail(fmt.Sprintf("%s%d@example.com", code.Code, i)).SetPasswordHash("demo").SetBalance(0).SaveX(ctx).ID
	}
	var wg sync.WaitGroup
	var success atomic.Int32
	start := make(chan struct{})
	for _, id := range ids {
		for range 2 {
			wg.Go(func() {
				<-start
				_, err := svc.Redeem(ctx, id, code.Code)
				if err == nil {
					success.Add(1)
				} else if !errors.Is(err, service.ErrRedeemCodeClaimed) && !errors.Is(err, service.ErrRedeemCodeExhausted) {
					t.Errorf("unexpected redeem: %v", err)
				}
			})
		}
	}
	close(start)
	wg.Wait()
	require.Equal(t, int32(10), success.Load())
	require.Equal(t, 10, client.RedeemCodeUsage.Query().Where(redeemcodeusage.RedeemCodeIDEQ(code.ID)).CountX(ctx))
	require.Equal(t, 10, client.RedeemCode.GetX(ctx, code.ID).UsedCount)
	require.Equal(t, 10, client.User.Query().Where(user.IDIn(ids...), user.BalanceEQ(8.88)).CountX(ctx))
	require.Equal(t, 8, client.User.Query().Where(user.IDIn(ids...), user.BalanceEQ(0)).CountX(ctx))
}

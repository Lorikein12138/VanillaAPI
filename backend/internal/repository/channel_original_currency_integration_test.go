//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	dbmigrations "github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestChannelOriginalCurrencyMigration(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	_, err := tx.ExecContext(ctx, `ALTER TABLE channel_model_pricing DROP COLUMN original_currency`)
	require.NoError(t, err)
	var channelID, id int64
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO channels (name) VALUES ('currency-migration') RETURNING id`).Scan(&channelID))
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO channel_model_pricing (channel_id,models,input_price) VALUES ($1,'["same"]',0.125) RETURNING id`, channelID).Scan(&id))
	sql, err := dbmigrations.FS.ReadFile("263_channel_pricing_original_currency.sql")
	require.NoError(t, err)
	for _, want := range []string{"", "USD"} {
		_, err = tx.ExecContext(ctx, string(sql))
		require.NoError(t, err)
		var currency string
		var price float64
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT original_currency,input_price FROM channel_model_pricing WHERE id=$1`, id).Scan(&currency, &price))
		require.Equal(t, want, currency)
		require.Equal(t, 0.125, price)
		_, err = tx.ExecContext(ctx, `UPDATE channel_model_pricing SET original_currency='USD' WHERE id=$1`, id)
		require.NoError(t, err)
	}
}

func TestChannelOriginalCurrencyRoundTrip(t *testing.T) {
	ctx := context.Background()
	channel := &service.Channel{}
	repo := newReasoningPricingIntegrationChannel(t, channel)
	pricing := service.ChannelModelPricing{ChannelID: channel.ID, Platform: service.PlatformOpenAI, Models: []string{"same"}, OriginalCurrency: "USD"}
	check := func(want string) {
		t.Helper()
		listed, err := repo.ListModelPricing(ctx, channel.ID)
		require.NoError(t, err)
		require.Len(t, listed, 1)
		require.Equal(t, want, listed[0].OriginalCurrency)
		batch, err := repo.batchLoadModelPricing(ctx, []int64{channel.ID})
		require.NoError(t, err)
		require.Len(t, batch[channel.ID], 1)
		require.Equal(t, want, batch[channel.ID][0].OriginalCurrency)
	}
	require.NoError(t, repo.CreateModelPricing(ctx, &pricing))
	check("USD")
	pricing.OriginalCurrency = "CNY"
	require.NoError(t, repo.UpdateModelPricing(ctx, &pricing))
	check("CNY")
	pricing.OriginalCurrency = "EUR"
	require.Error(t, repo.ReplaceModelPricing(ctx, channel.ID, []service.ChannelModelPricing{pricing}))
	check("CNY")
	pricing.OriginalCurrency = ""
	require.NoError(t, repo.ReplaceModelPricing(ctx, channel.ID, []service.ChannelModelPricing{pricing}))
	check("")
}

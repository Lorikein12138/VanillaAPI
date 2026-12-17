//go:build (unit && postgres) || integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestPostgresReferenceImagePricingAndSettlement(t *testing.T) {
	ctx := context.Background()
	db := openBaselineV0228Postgres(t, ctx)
	require.NoError(t, ApplyMigrations(ctx, db))

	channels := NewChannelRepository(db)
	channel := &service.Channel{
		Name: "seedream test", Status: "active",
		ModelPricing: []service.ChannelModelPricing{{
			Models: []string{"seedream-5.0-pro"}, Platform: service.PlatformOpenAI,
			BillingMode: service.BillingModeImage, PerRequestPrice: new(0.40),
			FreeReferenceImages: new(1), ExcessImagePrice: new(0.05),
		}},
	}
	require.NoError(t, channels.Create(ctx, channel))
	saved, err := channels.GetByID(ctx, channel.ID)
	require.NoError(t, err)
	require.Len(t, saved.ModelPricing, 1)
	require.Equal(t, new(1), saved.ModelPricing[0].FreeReferenceImages)
	require.Equal(t, new(0.05), saved.ModelPricing[0].ExcessImagePrice)
	saved.ModelPricing[0].FreeReferenceImages = nil
	saved.ModelPricing[0].ExcessImagePrice = nil
	require.NoError(t, channels.Update(ctx, saved))
	saved, err = channels.GetByID(ctx, channel.ID)
	require.NoError(t, err)
	require.Nil(t, saved.ModelPricing[0].FreeReferenceImages)
	require.Nil(t, saved.ModelPricing[0].ExcessImagePrice)
	require.Equal(t, new(0.40), saved.ModelPricing[0].PerRequestPrice)

	var userID, keyID, accountID int64
	require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO users (email, password_hash, balance)
		VALUES ('seedream-test@example.test', 'fixture', 10) RETURNING id`).Scan(&userID))
	require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO api_keys (user_id, key, name)
		VALUES ($1, 'seedream-fixture', 'seedream test') RETURNING id`, userID).Scan(&keyID))
	require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO accounts (name, platform, type)
		VALUES ('seedream test', 'openai', 'apikey') RETURNING id`).Scan(&accountID))

	billing := NewUsageBillingRepository(nil, db)
	logs := newUsageLogRepositoryWithSQL(nil, db)
	command := &service.UsageBillingCommand{
		RequestID: "seedream-reference-replay", UserID: userID, APIKeyID: keyID, AccountID: accountID,
		AccountType: service.AccountTypeAPIKey, BalanceCost: 1.70,
	}
	for _, first := range []bool{true, false} {
		result, err := billing.Apply(ctx, command)
		require.NoError(t, err)
		require.Equal(t, first, result.Applied)
		created, err := logs.Create(ctx, &service.UsageLog{
			RequestID: command.RequestID, UserID: userID, APIKeyID: keyID, AccountID: accountID,
			Model: "seedream-5.0-pro", ImageCount: 2, ReferenceImageCount: new(3), ReferenceImageCost: 0.10,
			TotalCost: 1.70, ActualCost: 1.70,
		})
		require.NoError(t, err)
		require.Equal(t, first, created)
	}

	var balance float64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT balance FROM users WHERE id = $1`, userID).Scan(&balance))
	require.InDelta(t, 8.30, balance, 1e-9)
	var logID int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT id FROM usage_logs WHERE request_id = $1`, command.RequestID).Scan(&logID))
	log, err := logs.GetByID(ctx, logID)
	require.NoError(t, err)
	require.Equal(t, 2, log.ImageCount)
	require.Equal(t, new(3), log.ReferenceImageCount)
	require.InDelta(t, 0.10, log.ReferenceImageCost, 1e-9)
	require.InDelta(t, 1.70, log.ActualCost, 1e-9)
}

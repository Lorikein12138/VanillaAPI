//go:build unit && postgres

package repository

import (
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func TestPostgresVideoRequestPricingRoundTrip(t *testing.T) {
	db := openBaselineV0228Postgres(t, t.Context())
	require.NoError(t, ApplyMigrations(t.Context(), db))
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Run("channel and account statistics", func(t *testing.T) {
		exerciseChannelVideoRequestPricingRoundTrip(t, &channelRepository{db: db})
	})
	t.Run("group and narrow patch", func(t *testing.T) {
		exerciseGroupVideoRequestPricingRoundTrip(t, newGroupRepositoryWithSQL(client, db))
	})
}

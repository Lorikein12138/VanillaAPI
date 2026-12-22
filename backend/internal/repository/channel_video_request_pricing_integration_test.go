//go:build integration

package repository

import "testing"

func TestChannelVideoRequestPricingRoundTrip(t *testing.T) {
	exerciseChannelVideoRequestPricingRoundTrip(t, &channelRepository{db: integrationDB})
}

func TestGroupVideoRequestPricingRoundTrip(t *testing.T) {
	exerciseGroupVideoRequestPricingRoundTrip(t, newGroupRepositoryWithSQL(integrationEntClient, integrationDB))
}

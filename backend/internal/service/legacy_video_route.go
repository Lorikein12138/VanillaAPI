package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Redis keeps the legacy pricing contract. Only collisions need an explicit
// mapping, stored under the same owner, lifetime and public ID as its quote.
const legacyVideoPrefix = "va-legacy-video-"

type legacyVideoRoute struct {
	Protocol, PublicID, UpstreamID, OriginHash string
	GroupID, AccountID                         int64
}

type legacyVideoRouteKey struct{}

type videoSourceAdmissionCache interface {
	ClaimVideoSource(ctx context.Context, source, token string, ttl time.Duration) (bool, error)
}

var errVideoSourceConflict = fmt.Errorf("%w: provider source already claimed", errVideoConflict)

// The source namespace is shared by all owners. Public IDs are owner scoped,
// but two owners must never establish separate billing identities for the same
// provider task on one account. Durable intents retain their SQL unique key;
// legacy sources retain their claim for the lifetime of the billing window.
func (s *AudioTaskService) claimVideoSource(ctx context.Context, protocol, raw string, accountID int64, token string, ttl time.Duration) error {
	if s.gateway == nil {
		return ErrBillingServiceUnavailable
	}
	cache, ok := s.gateway.cache.(videoSourceAdmissionCache)
	if !ok {
		return ErrBillingServiceUnavailable
	}
	source := fmt.Sprintf("%s:%d:%s", protocol, accountID, raw)
	claimed, err := cache.ClaimVideoSource(ctx, source, token, ttl)
	if err != nil {
		return err
	}
	if !claimed {
		return errVideoSourceConflict
	}
	return nil
}

func (s *AudioTaskService) claimVideoPublicID(ctx context.Context, protocol, raw string, userID, keyID, groupID, accountID int64) (bool, error) {
	if strings.HasPrefix(raw, legacyVideoPrefix) {
		return false, nil
	}
	if s.gateway == nil {
		return true, nil
	}
	// Cover concurrent publications between the SQL and Redis checks. This
	// short claim is never used for routing. Both authoritative records outlive it.
	if cache, ok := s.gateway.cache.(gatewayStickySessionAdmissionCache); ok {
		hash := "video-public:" + protocol + ":" + GrokMediaVideoRequestSessionHash(raw, userID, keyID)
		return cache.ClaimSessionAccountID(ctx, groupID, hash, accountID, time.Minute)
	}
	return true, nil
}

func (s *OpenAIGatewayService) deferLegacyVideoCreate(ctx context.Context, endpoint GrokMediaEndpoint) bool {
	return endpoint.IsVideoCreate() && s.audioTasks != nil && ctx.Value(videoQuoteAdmissionKey{}) != nil
}

// PublishLegacyVideo runs only after the upstream has accepted a create.
// A failure here must never enter account failover or repeat the POST.
func (s *OpenAIGatewayService) PublishLegacyVideo(ctx context.Context, c *gin.Context, key *APIKey, a *Account, endpoint GrokMediaEndpoint, result *OpenAIForwardResult, pending GrokVideoPendingBilling) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	publicKey := result.ResponseID
	if len(result.VideoResponseBody) > 0 {
		protocol, raw := VideoProtocolGrok, publicKey
		if endpoint.IsSeedance() {
			protocol, raw = VideoProtocolSeedance, strings.TrimPrefix(publicKey, "seedance:")
		}
		if !isSafeUpstreamPathSegment(raw) || videoCreateTaskID(endpoint, result.VideoResponseBody) != raw {
			return errVideoConflict
		}
		groupID := derefGroupID(key.GroupID)
		claimed, err := s.audioTasks.claimVideoPublicID(ctx, protocol, raw, key.UserID, key.ID, groupID, a.ID)
		if err != nil {
			return err
		}
		existing, err := s.audioTasks.repo.FindVideo(ctx, protocol, raw, key.UserID, key.ID, groupID)
		if err != nil {
			return err
		}
		taken, err := s.audioTasks.repo.VideoIdentityOccupied(ctx, protocol, raw, a.ID)
		if err != nil || taken {
			return errVideoConflict
		}
		old, err := s.audioTasks.legacyVideoOwner(ctx, protocol, raw, key.UserID, key.ID, key.GroupID)
		if err != nil || old == a.ID {
			return errVideoConflict
		}
		if existing != nil || !claimed || old > 0 {
			public := legacyVideoPrefix + uuid.NewString()
			publicKey = public
			if endpoint.IsSeedance() {
				publicKey = SeedanceTaskKey(public)
			}
			pending.LegacyVideo = &legacyVideoRoute{Protocol: protocol, PublicID: public, UpstreamID: raw, OriginHash: audioTaskOrigin(a), GroupID: groupID, AccountID: a.ID}
			result.VideoResponseBody, err = rewriteNativeVideoIdentity(protocol, raw, public, result.VideoResponseBody)
			if err != nil {
				return err
			}
			if protocol == VideoProtocolGrok {
				result.VideoResponseBody = rewriteGrokMediaVideoContentURLs(result.VideoResponseBody, raw, grokMediaContentProxyURL(c, public))
			}
		}
		// Hold through the original binding and billed-claim lifetimes. Never
		// delete on an ambiguous cache write: it may already have published the
		// only valid legacy identity. A subsequent POST is acceptance-unknown.
		if err := s.audioTasks.claimVideoSource(ctx, protocol, raw, a.ID, "legacy:"+uuid.NewString(), grokVideoRequestBindingTTL(s.cfg)+grokVideoBilledClaimTTL(s.cfg)); err != nil {
			return err
		}
	}
	bindErr := s.BindGrokMediaVideoRequestAccount(ctx, key.GroupID, publicKey, key.UserID, key.ID, a.ID)
	if bindErr != nil && len(result.VideoResponseBody) > 0 {
		return bindErr
	}
	if err := s.StoreGrokVideoPendingBilling(ctx, publicKey, key.UserID, key.ID, pending); err != nil {
		if err = s.StoreGrokVideoPendingBilling(ctx, publicKey, key.UserID, key.ID, pending); err != nil {
			return err
		}
	}
	if len(result.VideoResponseBody) > 0 {
		writeGrokMediaResponse(c, &http.Response{StatusCode: result.VideoResponseStatus, Header: result.ResponseHeaders}, result.VideoResponseBody, s.responseHeaderFilter)
	}
	return bindErr
}

func (s *OpenAIGatewayService) LegacyVideoContext(ctx context.Context, key *APIKey, accountID int64, id string) (context.Context, error) {
	protocol, public := VideoProtocolGrok, id
	if strings.HasPrefix(id, "seedance:") {
		protocol, public = VideoProtocolSeedance, strings.TrimPrefix(id, "seedance:")
	}
	if !strings.HasPrefix(public, legacyVideoPrefix) {
		return ctx, s.ValidateLegacyVideoBinding(ctx, key, accountID, id)
	}
	pending, err := s.LoadGrokVideoPendingBilling(ctx, id, key.UserID, key.ID)
	if err != nil || pending == nil {
		return ctx, errVideoConflict
	}
	// Historical raw IDs could have this prefix before aliases existed.
	if pending.LegacyVideo == nil && !pending.AudioGeneration && strings.TrimSpace(pending.Model) != "" {
		return ctx, s.ValidateLegacyVideoBinding(ctx, key, accountID, id)
	}
	route := pending.LegacyVideo
	if route == nil || s.audioTasks == nil {
		return ctx, errVideoConflict
	}
	if route.Protocol != protocol || route.PublicID != public || route.GroupID != derefGroupID(key.GroupID) || route.AccountID != accountID || !isSafeUpstreamPathSegment(route.UpstreamID) {
		return ctx, errVideoConflict
	}
	taken, err := s.audioTasks.repo.VideoIdentityOccupied(ctx, protocol, route.UpstreamID, accountID)
	if err != nil || taken {
		return ctx, errVideoConflict
	}
	return context.WithValue(ctx, legacyVideoRouteKey{}, route), nil
}

func legacyVideoForRequest(ctx context.Context, a *Account, protocol, public string) (*legacyVideoRoute, error) {
	route, _ := ctx.Value(legacyVideoRouteKey{}).(*legacyVideoRoute)
	if route != nil && (route.AccountID != a.ID || route.Protocol != protocol || route.PublicID != public || route.OriginHash != audioTaskOrigin(a)) {
		return nil, errVideoConflict
	}
	return route, nil
}

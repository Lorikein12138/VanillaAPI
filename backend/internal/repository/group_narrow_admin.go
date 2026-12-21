package repository

import (
	"context"
	"encoding/json"
	"slices"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *groupRepository) UpdateGroupNarrow(ctx context.Context, id int64, operation string, apply func(*service.Group) error) (*service.Group, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	txctx := dbent.NewTxContext(ctx, tx)
	row, err := tx.Client().Group.Query().Where(group.IDEQ(id), group.DeletedAtIsNil()).ForUpdate().Only(txctx)
	if err != nil {
		return nil, translatePersistenceError(err, service.ErrGroupNotFound, nil)
	}
	if principal := adminaccess.RestrictedFromContext(ctx); principal != nil {
		if operation == "display-icon" {
			if !slices.Contains(principal.Policy.GlobalPermissions, "groups.display-icon.write") {
				return nil, infraerrors.Forbidden("GROUP_ICON_FORBIDDEN", "Global display icon permission is required")
			}
		} else if !principal.Policy.AllowsGroupConfig("groups."+operation+".write", row.ID, row.Platform) {
			return nil, infraerrors.NotFound("SCOPED_GROUP_NOT_FOUND", "分组不存在")
		}
	}
	current := groupEntityToService(row)
	if err := apply(current); err != nil {
		return nil, err
	}
	builder := tx.Client().Group.UpdateOneID(id)
	switch operation {
	case "presentation":
		builder.SetDisplayCategory(current.DisplayCategory).SetModelType(service.EffectiveGroupModelType(current.ModelType)).SetModelPlazaOriginalPriceSource(service.EffectiveModelPlazaPriceSource(current.ModelPlazaOriginalPriceSource))
	case "display-icon":
		// Category-level icon is synchronized after the group row lock; no group columns change.
	case "peak-pricing":
		builder.SetPeakRateEnabled(current.PeakRateEnabled).SetPeakStart(current.PeakStart).SetPeakEnd(current.PeakEnd).SetPeakRateMultiplier(current.PeakRateMultiplier)
	case "model-pricing":
		pricing, err := json.Marshal(current.ModelPricing)
		if err != nil {
			return nil, err
		}
		builder.SetModelPricing(pricing).SetLongContextPricingEnabled(current.LongContextPricingEnabled)
	case "multimedia-pricing":
		builder.SetImageRateIndependent(current.ImageRateIndependent)
		builder.SetImageRateMultiplier(current.ImageRateMultiplier)
		if current.ImagePrice1K == nil {
			builder.ClearImagePrice1k()
		} else {
			builder.SetImagePrice1k(*current.ImagePrice1K)
		}
		if current.ImagePrice2K == nil {
			builder.ClearImagePrice2k()
		} else {
			builder.SetImagePrice2k(*current.ImagePrice2K)
		}
		if current.ImagePrice4K == nil {
			builder.ClearImagePrice4k()
		} else {
			builder.SetImagePrice4k(*current.ImagePrice4K)
		}
		if current.ImagePrice8K == nil {
			builder.ClearImagePrice8k()
		} else {
			builder.SetImagePrice8k(*current.ImagePrice8K)
		}
		builder.SetBatchImageDiscountMultiplier(current.BatchImageDiscountMultiplier)
		builder.SetBatchImageHoldMultiplier(current.BatchImageHoldMultiplier)
		builder.SetVideoRateIndependent(current.VideoRateIndependent)
		builder.SetVideoRateMultiplier(current.VideoRateMultiplier)
		if current.VideoPrice480P == nil {
			builder.ClearVideoPrice480p()
		} else {
			builder.SetVideoPrice480p(*current.VideoPrice480P)
		}
		if current.VideoPrice720P == nil {
			builder.ClearVideoPrice720p()
		} else {
			builder.SetVideoPrice720p(*current.VideoPrice720P)
		}
		if current.VideoPrice1080P == nil {
			builder.ClearVideoPrice1080p()
		} else {
			builder.SetVideoPrice1080p(*current.VideoPrice1080P)
		}
		if current.VideoPrice1440P == nil {
			builder.ClearVideoPrice1440p()
		} else {
			builder.SetVideoPrice1440p(*current.VideoPrice1440P)
		}
		if current.VideoPrice960P == nil {
			builder.ClearVideoPrice960p()
		} else {
			builder.SetVideoPrice960p(*current.VideoPrice960P)
		}
		if current.VideoPrice768P == nil {
			builder.ClearVideoPrice768p()
		} else {
			builder.SetVideoPrice768p(*current.VideoPrice768P)
		}
		builder.SetVideoModelPrices(current.VideoModelPrices)
		if current.AudioRealtimePricePerMin == nil {
			builder.ClearAudioRealtimePricePerMin()
		} else {
			builder.SetAudioRealtimePricePerMin(*current.AudioRealtimePricePerMin)
		}
		if current.AudioTTSPricePerMillionChars == nil {
			builder.ClearAudioTtsPricePerMillionChars()
		} else {
			builder.SetAudioTtsPricePerMillionChars(*current.AudioTTSPricePerMillionChars)
		}
		if current.AudioSTTPricePerHour == nil {
			builder.ClearAudioSttPricePerHour()
		} else {
			builder.SetAudioSttPricePerHour(*current.AudioSTTPricePerHour)
		}
		builder.SetImageCountBilling(current.ImageCountBilling)
	default:
		return nil, infraerrors.BadRequest("GROUP_NARROW_OPERATION", "Invalid narrow group operation")
	}
	if operation != "display-icon" {
		if _, err := builder.Save(txctx); err != nil {
			return nil, err
		}
	}
	if operation == "presentation" || operation == "display-icon" {
		if err := syncDisplayPlatformIcon(txctx, tx.Client(), row.DisplayCategory, current.DisplayCategory, current.DisplayPlatformIcon); err != nil {
			return nil, err
		}
	}
	if err := enqueueSchedulerOutbox(txctx, tx.Client(), service.SchedulerOutboxEventGroupChanged, nil, &id, nil); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return current, nil
}

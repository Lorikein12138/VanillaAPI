package service

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

type RedeemCodeUsage struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	UserEmail string    `json:"user_email"`
	Value     float64   `json:"value"`
	UsedAt    time.Time `json:"used_at"`
}

type RedeemCode struct {
	MaxUses        int
	UsedCount      int
	InternalCredit bool
	ID             int64
	Code           string
	Type           string
	Value          float64
	Status         string
	UsedBy         *int64
	UsedAt         *time.Time
	Notes          string
	CreatedAt      time.Time
	ExpiresAt      *time.Time

	GroupID      *int64
	ValidityDays int

	User  *User
	Group *Group
}

// IsInternalCredit 区分订单履约、后台调账与对外发放的兑换码。
func (r *RedeemCode) IsInternalCredit() bool {
	return r.InternalCredit || r.Type == AdjustmentTypeAdminBalance || r.Type == AdjustmentTypeAdminConcurrency
}

func (r *RedeemCode) IsUsed() bool {
	return r.Status == StatusUsed
}

func (r *RedeemCode) IsExpired() bool {
	return r.IsExpiredAt(time.Now())
}

func (r *RedeemCode) IsExpiredAt(now time.Time) bool {
	if r == nil {
		return false
	}
	if r.Status == StatusExpired {
		return true
	}
	return r.Status == StatusUnused && r.ExpiresAt != nil && !r.ExpiresAt.After(now)
}

func (r *RedeemCode) CanUse() bool {
	return r.Status == StatusUnused && !r.IsExpired()
}

func GenerateRedeemCode() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

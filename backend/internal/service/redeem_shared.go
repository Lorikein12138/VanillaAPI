package service

import (
	"context"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

func customBalanceCode(input *GenerateRedeemCodesInput) (*RedeemCode, error) {
	code := strings.TrimSpace(input.Code)
	limit := 1
	if input.MaxUses != nil {
		limit = *input.MaxUses
	}
	if input.Count != 1 || input.Type != RedeemTypeBalance || input.GroupID != nil || input.ValidityDays != 0 ||
		input.Value < 0.00000001 || input.Value >= 1e12 || math.IsNaN(input.Value) || math.IsInf(input.Value, 0) ||
		limit < 1 || limit > 100000 || code == "" || utf8.RuneCountInString(code) > 32 || strings.HasPrefix(strings.ToUpper(code), "PAY-") {
		return nil, ErrRedeemCodeInvalidCustom
	}
	for _, r := range code {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
			return nil, ErrRedeemCodeInvalidCustom
		}
	}
	return &RedeemCode{Code: code, MaxUses: limit, Type: RedeemTypeBalance, Value: input.Value, Status: StatusUnused, ExpiresAt: input.ExpiresAt}, nil
}

func (s *RedeemService) ListUsages(ctx context.Context, id int64, params pagination.PaginationParams) ([]RedeemCodeUsage, *pagination.PaginationResult, error) {
	return s.redeemRepo.ListUsages(ctx, id, params)
}

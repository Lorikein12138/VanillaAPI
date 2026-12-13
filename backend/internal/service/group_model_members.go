package service

import (
	"context"
	"fmt"
)

// Read-only directory projection. Legacy providers may only implement
// AccountGroupMembersRepository; never retry a failed batch as individual reads.
type groupModelMemberRepository interface {
	ListGroupModelMembers(ctx context.Context, groupIDs []int64) (map[int64][]Account, error)
}

func loadGroupModelMembers(ctx context.Context, repo AccountRepository, ids []int64) (map[int64][]Account, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if batch, ok := repo.(groupModelMemberRepository); ok {
		return batch.ListGroupModelMembers(ctx, ids)
	}
	members, ok := repo.(AccountGroupMembersRepository)
	if !ok {
		return nil, fmt.Errorf("account group member repository is unavailable")
	}
	out := make(map[int64][]Account, len(ids))
	for _, id := range ids {
		accounts, err := members.ListAllByGroup(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("list members for group %d: %w", id, err)
		}
		out[id] = accounts
	}
	return out, nil
}

package upstreamrefusal

import (
	"fmt"
	"slices"
	"time"
)

const (
	ModeOff     = "off"
	ModeObserve = "observe"
	ModeEnforce = "enforce"

	ScopeAccount = "account"
	ScopeGroup   = "group"
	ScopeSite    = "site"

	CategoryUncategorized = "uncategorized"
)

var categories = []string{"frontier_llm", "reasoning_extraction", "cyber", "bio", "general_harms", CategoryUncategorized}

type Config struct {
	Version         string   `json:"version"`
	Mode            string   `json:"mode"`
	Categories      []string `json:"categories"`
	AccountIDs      []int64  `json:"account_ids"`
	GroupIDs        []int64  `json:"group_ids"`
	Scope           string   `json:"scope"`
	LadderMinutes   []int64  `json:"ladder_minutes"`
	WindowHours     int64    `json:"window_hours"`
	AllowedCount    int64    `json:"allowed_count"`
	OverflowScope   string   `json:"overflow_scope"`
	OverflowHours   int64    `json:"overflow_hours"`
	ExemptUserIDs   []int64  `json:"exempt_user_ids"`
	SiteExemptUsers []int64  `json:"site_exempt_user_ids"`
}

func DefaultConfig() Config {
	return Config{
		Mode: ModeOff, Scope: ScopeAccount, OverflowScope: ScopeAccount,
		Categories: slices.Clone(categories), AccountIDs: []int64{}, GroupIDs: []int64{},
		LadderMinutes: []int64{5, 10, 15, 30, 60}, WindowHours: 3, AllowedCount: 5, OverflowHours: 24,
		ExemptUserIDs: []int64{}, SiteExemptUsers: []int64{},
	}
}

func (c Config) Validate() error {
	if c.Mode != ModeOff && c.Mode != ModeObserve && c.Mode != ModeEnforce {
		return fmt.Errorf("invalid mode")
	}
	if c.Scope != ScopeAccount && c.Scope != ScopeGroup {
		return fmt.Errorf("invalid cooldown scope")
	}
	if c.OverflowScope != ScopeAccount && c.OverflowScope != ScopeSite {
		return fmt.Errorf("invalid overflow scope")
	}
	for _, category := range c.Categories {
		if !slices.Contains(categories, category) {
			return fmt.Errorf("invalid refusal category")
		}
	}
	if len(c.LadderMinutes) == 0 {
		return fmt.Errorf("add at least one cooldown duration")
	}
	for index, minutes := range c.LadderMinutes {
		if !validDuration(minutes, time.Minute) || (index > 0 && minutes <= c.LadderMinutes[index-1]) {
			return fmt.Errorf("cooldown durations must be positive increasing whole minutes")
		}
	}
	if c.WindowHours < 1 || c.WindowHours > 168 || c.OverflowHours < 1 || c.OverflowHours > 720 {
		return fmt.Errorf("counting window must be 1 to 168 hours and overflow duration 1 to 720 hours")
	}
	if c.AllowedCount < 0 || c.AllowedCount > (1<<53)-1 {
		return fmt.Errorf("invalid allowed refusal count")
	}
	for _, ids := range [][]int64{c.AccountIDs, c.GroupIDs, c.ExemptUserIDs, c.SiteExemptUsers} {
		for _, id := range ids {
			if id <= 0 {
				return fmt.Errorf("invalid selected ID")
			}
		}
	}
	for _, id := range c.ExemptUserIDs {
		if slices.Contains(c.SiteExemptUsers, id) {
			return fmt.Errorf("a user can have only one exemption")
		}
	}
	return nil
}

func validDuration(number int64, unit time.Duration) bool {
	return number > 0 && number <= int64(time.Duration(1<<63-1)/unit)
}

func (c Config) normalized() Config {
	c.Categories = unique(c.Categories)
	c.AccountIDs = unique(c.AccountIDs)
	c.GroupIDs = unique(c.GroupIDs)
	c.ExemptUserIDs = unique(c.ExemptUserIDs)
	c.SiteExemptUsers = unique(c.SiteExemptUsers)
	c.LadderMinutes = slices.Clone(c.LadderMinutes)
	return c
}

func unique[T comparable](values []T) []T {
	result := make([]T, 0, len(values))
	seen := make(map[T]bool, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func (c Config) tracks(user, account, group int64) bool {
	return c.Mode != ModeOff && user > 0 && account > 0 && !slices.Contains(c.ExemptUserIDs, user) &&
		(len(c.AccountIDs) == 0 || slices.Contains(c.AccountIDs, account)) &&
		(len(c.GroupIDs) == 0 || slices.Contains(c.GroupIDs, group))
}

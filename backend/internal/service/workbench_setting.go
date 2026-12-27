package service

import (
	"context"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func (s *SettingService) workbenchEnabled(values map[string]string) bool {
	return s != nil && s.cfg != nil && s.cfg.RunMode != config.RunModeSimple &&
		values[SettingKeyCreationWorkbenchEnabled] == "true"
}

// WorkbenchEnabled reads the authoritative setting before accepting work.
// Previously submitted jobs and private downloads are independent of the switch.
func (s *SettingService) WorkbenchEnabled(ctx context.Context) (bool, error) {
	if s == nil || s.settingRepo == nil || s.cfg == nil {
		return false, errors.New("workbench settings unavailable")
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyCreationWorkbenchEnabled})
	if err != nil {
		return false, err
	}
	return s.workbenchEnabled(values), nil
}

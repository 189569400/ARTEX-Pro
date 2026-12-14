package server

import (
	"encoding/json"
	"log"

	"github.com/wpsec/ARTEX-local/runner"
)

const settingSandboxProfile = "sandbox_profile"

func (s *Server) sandboxProfile() runner.SandboxProfile {
	profile := runner.DefaultSandboxProfile()
	if s == nil || s.m == nil || s.m.pg == nil {
		return profile
	}
	raw, ok, err := s.m.pg.GetSetting(settingSandboxProfile)
	if err != nil {
		log.Printf("[sandbox-settings] 读取沙箱配置失败，使用默认值: %v", err)
		return profile
	}
	if !ok {
		return profile
	}
	var stored runner.SandboxProfile
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		log.Printf("[sandbox-settings] 沙箱配置格式无效，使用默认值: %v", err)
		return profile
	}
	if err := stored.Validate(); err != nil {
		log.Printf("[sandbox-settings] 沙箱配置无效，使用默认值: %v", err)
		return profile
	}
	return stored
}

// deface_profile.go 负责 OSD 还原档案的读写。
//
// 为什么落盘而不是只放内存：deface 与 undeface 是两次独立运行
// （现场常常先破坏、过几小时再还原），内存里的快照活不过进程退出。
package functions

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

// SaveDefaceProfile 把还原档案写到 ~/.pwncamera/deface-<host>.json。
func SaveDefaceProfile(profile *onvif.DefaceProfile) error {
	if profile == nil {
		return nil
	}

	path := storage.DefaceProfilePath(profile.Host)

	if err := os.MkdirAll(filepath.Dir(path), constants.DIR_PERMISSION); err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, encoded, constants.FILE_PERMISSION)
}

// LoadDefaceProfile 读取目标的还原档案。
func LoadDefaceProfile(host string) (*onvif.DefaceProfile, error) {
	path := storage.DefaceProfilePath(host)

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var profile onvif.DefaceProfile
	if err := json.Unmarshal(raw, &profile); err != nil {
		return nil, err
	}

	return &profile, nil
}

package tests

import (
	"os"
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/model"
	"github.com/ctkqiang/pwncamera/internal/storage"
)

func TestVaultEncryptDecryptAndTamperProtection(t *testing.T) {
	plaintext := []byte("target:\n  host: 192.168.1.10\nonvif:\n  password: UltraSecretValue!\n")

	sealed, err := storage.EncryptCachePayload(plaintext, "correct-horse-battery")
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}

	if !storage.IsEncryptedPayload(sealed) {
		t.Fatal("密文缺少信封头标识")
	}
	if strings.Contains(string(sealed), "UltraSecretValue!") {
		t.Fatal("加密结果不应包含明文口令")
	}

	// 正确口令解密。
	restored, err := storage.DecryptCachePayload(sealed, "correct-horse-battery")
	if err != nil {
		t.Fatalf("解密失败: %v", err)
	}
	if string(restored) != string(plaintext) {
		t.Fatalf("解密内容不一致: %q", string(restored))
	}

	// 错误口令必须报错。
	if _, err := storage.DecryptCachePayload(sealed, "wrong-key"); err != storage.ErrVaultDecryptFailed {
		t.Errorf("错误口令应返回 ErrVaultDecryptFailed，实际 %v", err)
	}

	// 空口令必须提示缺密钥。
	if _, err := storage.DecryptCachePayload(sealed, ""); err != storage.ErrVaultKeyRequired {
		t.Errorf("空口令应返回 ErrVaultKeyRequired，实际 %v", err)
	}

	// 篡改密文应被 GCM 鉴权拦截。
	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-4] ^= 0xFF
	if _, err := storage.DecryptCachePayload(tampered, "correct-horse-battery"); err != storage.ErrVaultDecryptFailed {
		t.Errorf("篡改密文应返回 ErrVaultDecryptFailed，实际 %v", err)
	}
}

func TestCacheLockUnlockAndTransparentSaveLoad(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PWNCAMERA_HOME", home)
	t.Setenv("PWNCAMERA_VAULT_KEY", "")

	// 1. 先明文写入一条缓存。
	storage.UpsertOnvifSuccess("192.168.1.88", model.OnvifAuth{
		Host:     "192.168.1.88",
		Port:     8000,
		Username: "admin",
		Password: "PlainPassword999",
	}, "Dahua", nil)

	total, enc, plain := storage.CacheVaultStats()
	if total != 1 || enc != 0 || plain != 1 {
		t.Fatalf("初始统计异常: total=%d enc=%d plain=%d", total, enc, plain)
	}

	// 2. LockAllCaches 原地加密。
	locked, skipped, err := storage.LockAllCaches("vault-master-key")
	if err != nil || locked != 1 || skipped != 0 {
		t.Fatalf("LockAllCaches 失败: locked=%d skipped=%d err=%v", locked, skipped, err)
	}

	raw, err := os.ReadFile(storage.CachePath("192.168.1.88"))
	if err != nil {
		t.Fatalf("读取加密缓存文件失败: %v", err)
	}
	if !storage.IsEncryptedPayload(raw) || strings.Contains(string(raw), "PlainPassword999") {
		t.Fatalf("落盘缓存未正确加密: %s", string(raw))
	}

	// 3. 未设密钥时 LoadTargetDetailed 返回 ErrVaultKeyRequired。
	if _, err := storage.LoadTargetDetailed("192.168.1.88"); err != storage.ErrVaultKeyRequired {
		t.Errorf("缺密钥应报错 ErrVaultKeyRequired，实际 %v", err)
	}

	// 4. 设置密钥后可透明读取，新保存的条目也自动加密。
	t.Setenv("PWNCAMERA_VAULT_KEY", "vault-master-key")
	doc := storage.LoadTarget("192.168.1.88")
	if doc == nil || doc.Onvif.Auth == nil || doc.Onvif.Auth.Password != "PlainPassword999" {
		t.Fatalf("加密缓存读回失败: %+v", doc)
	}

	storage.UpsertOnvifSuccess("192.168.1.89", model.OnvifAuth{
		Host:     "192.168.1.89",
		Port:     80,
		Username: "root",
		Password: "AutoEncryptedPass",
	}, "Axis", nil)

	total, enc, plain = storage.CacheVaultStats()
	if total != 2 || enc != 2 || plain != 0 {
		t.Fatalf("自动加密后统计异常: total=%d enc=%d plain=%d", total, enc, plain)
	}

	// 5. UnlockAllCaches 还原为明文。
	unlocked, skipped, err := storage.UnlockAllCaches("vault-master-key")
	if err != nil || unlocked != 2 || skipped != 0 {
		t.Fatalf("UnlockAllCaches 失败: unlocked=%d skipped=%d err=%v", unlocked, skipped, err)
	}

	total, enc, plain = storage.CacheVaultStats()
	if total != 2 || enc != 0 || plain != 2 {
		t.Fatalf("解密后统计异常: total=%d enc=%d plain=%d", total, enc, plain)
	}
}

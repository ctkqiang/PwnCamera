// vault.go 实现本地凭据缓存的纯 Go AES-256-GCM 静态加密（PBKDF2-HMAC-SHA256）。
//
// 动机：~/.pwncamera/cache/<host>.yaml 中包含摄像头明文口令；在笔记本电脑
// 或 Android/Termux 共享存储（FUSE 忽略 0600 权限）上，开启静态加密可避免
// 本地缓存文件直接暴露凭据。全程仅依赖 Go 标准库，零外部依赖。
package storage

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/constants"
)

const (
	vaultHeader      = "PWNCAMERA-VAULT-V1\n"
	vaultSaltSize    = 16
	vaultNonceSize   = 12
	vaultKeySize     = 32
	vaultPBKDF2Iters = 100000
)

var (
	// ErrVaultKeyRequired 表示遇到加密缓存文件但未提供 PWNCAMERA_VAULT_KEY。
	ErrVaultKeyRequired = errors.New("缓存已加密，请先设置环境变量 PWNCAMERA_VAULT_KEY")
	// ErrVaultDecryptFailed 表示解密失败（口令错误或密文被篡改）。
	ErrVaultDecryptFailed = errors.New("缓存解密失败：口令错误或文件已损坏")
)

// VaultPassphrase 读取环境变量 PWNCAMERA_VAULT_KEY；为空表示未启用加密模式。
func VaultPassphrase() string {
	return os.Getenv("PWNCAMERA_VAULT_KEY")
}

// IsEncryptedPayload 判断原始字节流是否为 pwncamera 加密信封格式。
func IsEncryptedPayload(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte(vaultHeader))
}

// EncryptCachePayload 使用随机盐 + PBKDF2-HMAC-SHA256 + AES-256-GCM 加密缓存明文。
func EncryptCachePayload(plaintext []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("加密口令不能为空")
	}

	salt := make([]byte, vaultSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("生成随机盐失败: %w", err)
	}

	key := pbkdf2SHA256([]byte(passphrase), salt, vaultPBKDF2Iters, vaultKeySize)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, vaultNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("生成随机随机数失败: %w", err)
	}

	ciphertext := gcm.Seal(nil, nonce, plaintext, []byte(vaultHeader))

	blob := make([]byte, 0, len(salt)+len(nonce)+len(ciphertext))
	blob = append(blob, salt...)
	blob = append(blob, nonce...)
	blob = append(blob, ciphertext...)

	encoded := base64.StdEncoding.EncodeToString(blob)
	return []byte(vaultHeader + encoded + "\n"), nil
}

// DecryptCachePayload 解密 pwncamera AES-256-GCM 缓存信封。
func DecryptCachePayload(raw []byte, passphrase string) ([]byte, error) {
	if !IsEncryptedPayload(raw) {
		return raw, nil
	}

	if passphrase == "" {
		return nil, ErrVaultKeyRequired
	}

	body := strings.TrimSpace(string(raw[len(vaultHeader):]))
	blob, err := base64.StdEncoding.DecodeString(body)
	if err != nil || len(blob) <= vaultSaltSize+vaultNonceSize {
		return nil, ErrVaultDecryptFailed
	}

	salt := blob[:vaultSaltSize]
	nonce := blob[vaultSaltSize : vaultSaltSize+vaultNonceSize]
	ciphertext := blob[vaultSaltSize+vaultNonceSize:]

	key := pbkdf2SHA256([]byte(passphrase), salt, vaultPBKDF2Iters, vaultKeySize)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(vaultHeader))
	if err != nil {
		return nil, ErrVaultDecryptFailed
	}

	return plaintext, nil
}

// pbkdf2SHA256 按 RFC 2898 实现纯标准库 PBKDF2-HMAC-SHA256（兼容 Go 1.22，零外部依赖）。
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	hashLen := sha256.Size
	numBlocks := (keyLen + hashLen - 1) / hashLen
	derived := make([]byte, 0, numBlocks*hashLen)

	var blockIndex [4]byte
	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(blockIndex[:], uint32(block))

		prf := hmac.New(sha256.New, password)
		prf.Write(salt)
		prf.Write(blockIndex[:])
		u := prf.Sum(nil)

		t := make([]byte, len(u))
		copy(t, u)

		for round := 1; round < iter; round++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(nil)
			for i := range t {
				t[i] ^= u[i]
			}
		}

		derived = append(derived, t...)
	}

	return derived[:keyLen]
}

// CacheVaultStats 统计缓存目录中的总条目、加密条目与明文条目数量。
func CacheVaultStats() (total int, encrypted int, plaintext int) {
	entries, err := os.ReadDir(Runtime().Cache)
	if err != nil {
		return 0, 0, 0
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}

		raw, readErr := os.ReadFile(filepath.Join(Runtime().Cache, entry.Name()))
		if readErr != nil {
			continue
		}

		total++
		if IsEncryptedPayload(raw) {
			encrypted++
		} else {
			plaintext++
		}
	}

	return total, encrypted, plaintext
}

// LockAllCaches 将缓存目录下所有明文 YAML 文件原子加密为 AES-256-GCM。
func LockAllCaches(passphrase string) (encrypted int, skipped int, err error) {
	if passphrase == "" {
		return 0, 0, ErrVaultKeyRequired
	}

	cacheDir := Runtime().Cache
	entries, readErr := os.ReadDir(cacheDir)
	if readErr != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return 0, 0, nil
		}
		return 0, 0, readErr
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}

		path := filepath.Join(cacheDir, entry.Name())
		raw, fileErr := os.ReadFile(path)
		if fileErr != nil {
			return encrypted, skipped, fileErr
		}

		if IsEncryptedPayload(raw) {
			skipped++
			continue
		}

		sealed, encErr := EncryptCachePayload(raw, passphrase)
		if encErr != nil {
			return encrypted, skipped, encErr
		}

		if writeErr := writeFileAtomically(path, sealed); writeErr != nil {
			return encrypted, skipped, writeErr
		}

		encrypted++
	}

	return encrypted, skipped, nil
}

// UnlockAllCaches 将缓存目录下所有加密文件原子解密还原为明文 YAML。
func UnlockAllCaches(passphrase string) (decrypted int, skipped int, err error) {
	if passphrase == "" {
		return 0, 0, ErrVaultKeyRequired
	}

	cacheDir := Runtime().Cache
	entries, readErr := os.ReadDir(cacheDir)
	if readErr != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return 0, 0, nil
		}
		return 0, 0, readErr
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}

		path := filepath.Join(cacheDir, entry.Name())
		raw, fileErr := os.ReadFile(path)
		if fileErr != nil {
			return decrypted, skipped, fileErr
		}

		if !IsEncryptedPayload(raw) {
			skipped++
			continue
		}

		plain, decErr := DecryptCachePayload(raw, passphrase)
		if decErr != nil {
			return decrypted, skipped, fmt.Errorf("%s: %w", entry.Name(), decErr)
		}

		if writeErr := writeFileAtomically(path, plain); writeErr != nil {
			return decrypted, skipped, writeErr
		}

		decrypted++
	}

	return decrypted, skipped, nil
}

func writeFileAtomically(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), constants.DIR_PERMISSION); err != nil {
		return err
	}

	temporary, err := os.CreateTemp(filepath.Dir(path), ".cache-*.yaml")
	if err != nil {
		return err
	}

	temporaryPath := temporary.Name()
	defer func() { _ = os.Remove(temporaryPath) }()

	if _, err := temporary.Write(content); err != nil {
		_ = temporary.Close()
		return err
	}

	if err := temporary.Chmod(constants.FILE_PERMISSION); err != nil {
		_ = temporary.Close()
		return err
	}

	if err := temporary.Close(); err != nil {
		return err
	}

	return os.Rename(temporaryPath, path)
}

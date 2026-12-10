package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// 配置文件里的敏感字段落盘时加密，带这个前缀的是密文，没有前缀按老版本的明文读
const secretCipherPrefix = "enc:v1:"

// 主密钥文件：放在数据卷里，权限 0600
// 也可以用环境变量 AFRP_WEB_MASTER_KEY 指定（32 字节的 hex 或 base64），
// 主密钥丢了密文就解不开，只能重新登录拿新的密钥
func masterKeyPath() string {
	return filepath.Join(configDir, "master.key")
}

// 读取主密钥：环境变量优先，其次数据卷里的密钥文件，都没有就现生成一个
func loadMasterKey() ([]byte, error) {
	if v := strings.TrimSpace(os.Getenv("AFRP_WEB_MASTER_KEY")); v != "" {
		if key, ok := decodeMasterKey(v); ok {
			return key, nil
		}
		return nil, fmt.Errorf("AFRP_WEB_MASTER_KEY 格式不对：需要 32 字节的 hex 或 base64")
	}

	path := masterKeyPath()
	if data, err := os.ReadFile(path); err == nil && len(data) == 32 {
		return data, nil
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, key, 0600); err != nil {
		return nil, err
	}
	return key, nil
}

func decodeMasterKey(v string) ([]byte, bool) {
	if b, err := hex.DecodeString(v); err == nil && len(b) == 32 {
		return b, true
	}
	if b, err := base64.StdEncoding.DecodeString(v); err == nil && len(b) == 32 {
		return b, true
	}
	if b, err := base64.RawStdEncoding.DecodeString(v); err == nil && len(b) == 32 {
		return b, true
	}
	return nil, false
}

// 加密一段明文，返回带前缀的密文；空串原样返回
func encryptSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	key, err := loadMasterKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return secretCipherPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// 解密一段密文；老版本的明文原样返回
// 第二个返回值 false 表示解不开（多半是主密钥换了）
func decryptSecret(stored string) (string, bool) {
	if stored == "" {
		return "", true
	}
	if !strings.HasPrefix(stored, secretCipherPrefix) {
		return stored, true
	}
	key, err := loadMasterKey()
	if err != nil {
		log.Printf("读取主密钥失败，无法解密配置里的密钥：%v", err)
		return "", false
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		log.Printf("主密钥无效，无法解密配置里的密钥：%v", err)
		return "", false
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		log.Printf("主密钥无效，无法解密配置里的密钥：%v", err)
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, secretCipherPrefix))
	if err != nil || len(raw) < gcm.NonceSize() {
		log.Printf("配置里的密钥密文已损坏，无法解密")
		return "", false
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		log.Printf("配置里的密钥解密失败，主密钥可能已被更换，请重新登录获取密钥")
		return "", false
	}
	return string(plain), true
}

// 解不开时保留原密文，不丢数据，但这份密文当密钥用不了
func decryptOrKeep(stored string) string {
	plain, ok := decryptSecret(stored)
	if ok {
		return plain
	}
	return stored
}

// 值还是密文说明解不开，当成没有密钥
func usableSecret(v string) string {
	if strings.HasPrefix(v, secretCipherPrefix) {
		return ""
	}
	return v
}

// 落盘前把敏感字段加密
func (c Config) forStorage() Config {
	out := c
	if v, err := encryptSecret(c.ClientSecret); err != nil {
		log.Printf("加密客户端密钥失败，本次按明文保存：%v", err)
		out.ClientSecret = c.ClientSecret
	} else {
		out.ClientSecret = v
	}
	if v, err := encryptSecret(c.LoginToken); err != nil {
		log.Printf("加密登录令牌失败，本次按明文保存：%v", err)
		out.LoginToken = c.LoginToken
	} else {
		out.LoginToken = v
	}
	if v, err := encryptSecret(c.WebServerPassword); err != nil {
		log.Printf("加密管理面板密码失败，本次按明文保存：%v", err)
		out.WebServerPassword = c.WebServerPassword
	} else {
		out.WebServerPassword = v
	}
	if len(c.AccountSecrets) > 0 {
		secrets := make(map[string]string, len(c.AccountSecrets))
		for k, v := range c.AccountSecrets {
			enc, err := encryptSecret(v)
			if err != nil {
				log.Printf("加密账号 %s 的密钥失败，本次按明文保存：%v", k, err)
				enc = v
			}
			secrets[k] = enc
		}
		out.AccountSecrets = secrets
	}
	return out
}

// 读进内存后把敏感字段解密
func (c *Config) decryptSecrets() {
	c.ClientSecret = decryptOrKeep(c.ClientSecret)
	c.LoginToken = decryptOrKeep(c.LoginToken)
	c.WebServerPassword = decryptOrKeep(c.WebServerPassword)
	if len(c.AccountSecrets) > 0 {
		secrets := make(map[string]string, len(c.AccountSecrets))
		for k, v := range c.AccountSecrets {
			secrets[k] = decryptOrKeep(v)
		}
		c.AccountSecrets = secrets
	}
}

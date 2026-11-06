package config

import (
	"crypto/rand"
	"errors"
	"net"
	"strconv"
	"strings"
)

// ResolveClientAuthKey is called before the HTTP service starts. Tests and
// library imports may use random ephemeral keys, but runtime defaults cannot.
func ResolveClientAuthKey(secret, mode string, development bool, bind string) ([]byte, error) {
	if development {
		if strings.EqualFold(strings.TrimSpace(mode), "release") {
			return nil, errors.New("release 模式不允许开发认证豁免")
		}
		host, port, err := net.SplitHostPort(bind)
		ip := net.ParseIP(host)
		number, portErr := strconv.Atoi(port)
		if err != nil || ip == nil || !ip.IsLoopback() || portErr != nil || number < 1 || number > 65535 {
			return nil, errors.New("开发认证模式必须显式绑定 BACKEND_BIND=127.0.0.1:端口 或 [::1]:端口")
		}
	}
	if secret != "" {
		if len(secret) < 32 || strings.TrimSpace(secret) == "" || strings.HasPrefix(secret, "dev_temporary_key_change_me_") {
			return nil, errors.New("JWT_SECRET 必须是至少 32 字符的独立随机密钥，不能使用旧开发密钥")
		}
		return []byte(secret), nil
	}
	if !development {
		return nil, errors.New("JWT_SECRET 未配置；拒绝启动 HTTP 服务")
	}
	return RandomClientAuthKey()
}
func RandomClientAuthKey() ([]byte, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, errors.New("无法生成安全的临时认证密钥")
	}
	return key, nil
}

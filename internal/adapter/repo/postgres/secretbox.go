package postgres

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

type encryptedEnvelope struct {
	EncV1 string `json:"__enc_v1"`
}

func resolveConfigKey() []byte {
	for _, envName := range []string{"CONFIG_ENCRYPTION_KEY", "ENCRYPTION_KEY", "API_KEY", "API_KEYS"} {
		v := strings.TrimSpace(os.Getenv(envName))
		if envName == "API_KEYS" && v != "" {
			for _, part := range strings.Split(v, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					v = trimmed
					break
				}
			}
		}
		if v != "" {
			sum := sha256.Sum256([]byte("cfg-aes256gcm:" + v))
			return sum[:]
		}
	}
	return nil
}

func encryptConfigJSON(cfg map[string]string) ([]byte, error) {
	if len(cfg) == 0 {
		return []byte("{}"), nil
	}
	plain, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	key := resolveConfigKey()
	if len(key) == 0 {
		return plain, nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nonce, nonce, plain, nil)
	return json.Marshal(encryptedEnvelope{EncV1: base64.StdEncoding.EncodeToString(sealed)})
}

func decryptConfigJSON(raw []byte) (map[string]string, error) {
	out := make(map[string]string)
	if len(raw) == 0 {
		return out, nil
	}
	var env encryptedEnvelope
	if err := json.Unmarshal(raw, &env); err == nil && env.EncV1 != "" {
		key := resolveConfigKey()
		if len(key) == 0 {
			return nil, fmt.Errorf("encrypted provider config found but no encryption key is configured")
		}
		sealed, err := base64.StdEncoding.DecodeString(env.EncV1)
		if err != nil {
			return nil, fmt.Errorf("decode encrypted provider config: %w", err)
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, fmt.Errorf("init aes cipher: %w", err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("init gcm cipher: %w", err)
		}
		ns := gcm.NonceSize()
		if len(sealed) <= ns {
			return nil, fmt.Errorf("invalid encrypted provider config payload")
		}
		plain, err := gcm.Open(nil, sealed[:ns], sealed[ns:], nil)
		if err != nil {
			return nil, fmt.Errorf("decrypt provider config (wrong encryption key?): %w", err)
		}
		if err := json.Unmarshal(plain, &out); err != nil {
			return nil, fmt.Errorf("parse decrypted provider config: %w", err)
		}
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse provider config: %w", err)
	}
	return out, nil
}

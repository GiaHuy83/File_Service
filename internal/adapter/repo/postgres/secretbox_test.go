package postgres

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSecretBox_RoundTripAndErrors(t *testing.T) {
	t.Setenv("CONFIG_ENCRYPTION_KEY", "dedicated-secret-123")
	t.Setenv("ENCRYPTION_KEY", "")
	t.Setenv("API_KEY", "")
	t.Setenv("API_KEYS", "")

	input := map[string]string{
		"access_key_id":     "ak_test",
		"secret_access_key": "sk_super_secret",
	}
	sealed, err := encryptConfigJSON(input)
	if err != nil {
		t.Fatalf("encryptConfigJSON: %v", err)
	}
	if strings.Contains(string(sealed), "sk_super_secret") {
		t.Fatalf("expected encrypted payload, got plaintext: %s", string(sealed))
	}

	got, err := decryptConfigJSON(sealed)
	if err != nil {
		t.Fatalf("decryptConfigJSON: %v", err)
	}
	if got["secret_access_key"] != "sk_super_secret" {
		t.Fatalf("got %q, want sk_super_secret", got["secret_access_key"])
	}

	// Wrong key must return an error (never silently return empty map).
	t.Setenv("CONFIG_ENCRYPTION_KEY", "wrong-key")
	if _, err := decryptConfigJSON(sealed); err == nil {
		t.Fatalf("expected error when decrypting with wrong key")
	}

	// Missing key must return an error for encrypted envelopes.
	t.Setenv("CONFIG_ENCRYPTION_KEY", "")
	if _, err := decryptConfigJSON(sealed); err == nil {
		t.Fatalf("expected error when decrypting with no key configured")
	}
}

func TestSecretBox_APIKeysCSVUsesFirstEntry(t *testing.T) {
	t.Setenv("CONFIG_ENCRYPTION_KEY", "")
	t.Setenv("ENCRYPTION_KEY", "")
	t.Setenv("API_KEY", "")
	t.Setenv("API_KEYS", " first-key ")

	input := map[string]string{"service_role_key": "sb_secret"}
	sealed, err := encryptConfigJSON(input)
	if err != nil {
		t.Fatalf("encryptConfigJSON: %v", err)
	}
	if strings.Contains(string(sealed), "sb_secret") {
		t.Fatalf("expected encrypted payload using API_KEYS fallback, got plaintext: %s", string(sealed))
	}

	// Appending a second key must still decrypt using the first key.
	t.Setenv("API_KEYS", "first-key, second-key, third-key")
	got, err := decryptConfigJSON(sealed)
	if err != nil {
		t.Fatalf("decryptConfigJSON with rotated API_KEYS list: %v", err)
	}
	if got["service_role_key"] != "sb_secret" {
		t.Fatalf("got %q, want sb_secret", got["service_role_key"])
	}
}

func TestSecretBox_LegacyPlaintextJSON(t *testing.T) {
	t.Setenv("CONFIG_ENCRYPTION_KEY", "")
	t.Setenv("ENCRYPTION_KEY", "")
	t.Setenv("API_KEY", "")
	t.Setenv("API_KEYS", "")

	raw, _ := json.Marshal(map[string]string{"bucket": "media"})
	got, err := decryptConfigJSON(raw)
	if err != nil {
		t.Fatalf("decryptConfigJSON plaintext: %v", err)
	}
	if got["bucket"] != "media" {
		t.Fatalf("got %q, want media", got["bucket"])
	}
}

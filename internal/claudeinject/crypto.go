package claudeinject

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
)

// jsonMarshal is a tiny wrapper so splitconfig.go can encode the worker grant
// without importing encoding/json there.
func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

// hmacSHA256 returns the HMAC-SHA256 of msg keyed with key.
func hmacSHA256(key []byte, msg string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	return mac.Sum(nil)
}

package artifact

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

func ShellToken(id string) (string, error) {
	key, err := pageSecret()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("artifact-shell\x00" + id))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func ShellTokenOK(id, token string) bool {
	want, err := ShellToken(id)
	return err == nil && token != "" && hmac.Equal([]byte(want), []byte(token))
}

package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// GenerateStreamToken creates an HMAC-SHA256 signed ephemeral token authorizing
// playback or download of mediaPath for userID until expiry elapses.
func (s *Store) GenerateStreamToken(userID int64, mediaPath string, expiry time.Duration) (string, error) {
	if userID <= 0 || mediaPath == "" {
		return "", ErrInvalidInput
	}

	exp := time.Now().UTC().Add(expiry).Unix()
	payload := fmt.Sprintf("%d:%d:%s", userID, exp, mediaPath)
	encodedPayload := base64.RawURLEncoding.EncodeToString([]byte(payload))
	sig := hex.EncodeToString(s.signStorePayload(encodedPayload))
	return encodedPayload + "." + sig, nil
}

// ValidateStreamToken verifies tokenStr's signature, expiration, and mediaPath binding,
// returning the authorized userID.
func (s *Store) ValidateStreamToken(tokenStr, mediaPath string) (int64, error) {
	parts := strings.Split(tokenStr, ".")
	if len(parts) != 2 {
		return 0, ErrUnauthorized
	}

	encodedPayload, providedSigHex := parts[0], parts[1]
	providedSig, err := hex.DecodeString(providedSigHex)
	if err != nil {
		return 0, ErrUnauthorized
	}

	expectedSig := s.signStorePayload(encodedPayload)
	if !hmac.Equal(providedSig, expectedSig) {
		return 0, ErrUnauthorized
	}

	rawPayload, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return 0, ErrUnauthorized
	}

	fields := strings.SplitN(string(rawPayload), ":", 3)
	if len(fields) != 3 {
		return 0, ErrUnauthorized
	}

	userID, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || userID <= 0 {
		return 0, ErrUnauthorized
	}

	expUnix, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || time.Now().UTC().Unix() > expUnix {
		return 0, ErrUnauthorized
	}

	if fields[2] != mediaPath {
		return 0, ErrUnauthorized
	}

	return userID, nil
}

func (s *Store) signStorePayload(encodedPayload string) []byte {
	mac := hmac.New(sha256.New, s.tokenSecret)
	_, _ = mac.Write([]byte(encodedPayload))
	return mac.Sum(nil)
}

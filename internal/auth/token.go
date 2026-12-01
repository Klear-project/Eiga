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
// playback or download of mediaID for userID until expiry elapses.
func (s *Service) GenerateStreamToken(userID, mediaID string, expiry time.Duration) (string, error) {
	if userID == "" || mediaID == "" {
		return "", ErrInvalidInput
	}

	exp := time.Now().UTC().Add(expiry).Unix()
	payload := fmt.Sprintf("%s:%s:%d", userID, mediaID, exp)
	encodedPayload := base64.RawURLEncoding.EncodeToString([]byte(payload))
	sig := s.signPayload(encodedPayload)
	return encodedPayload + "." + sig, nil
}

// ValidateStreamToken verifies tokenStr's signature, expiration, and mediaID binding,
// returning the authorized userID.
func (s *Service) ValidateStreamToken(tokenStr, mediaID string) (string, error) {
	parts := strings.Split(tokenStr, ".")
	if len(parts) != 2 {
		return "", ErrUnauthorized
	}

	encodedPayload, providedSigHex := parts[0], parts[1]
	providedSig, err := hex.DecodeString(providedSigHex)
	if err != nil {
		return "", ErrUnauthorized
	}

	expectedSig := s.signPayloadBytes(encodedPayload)
	if !hmac.Equal(providedSig, expectedSig) {
		return "", ErrUnauthorized
	}

	rawPayload, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return "", ErrUnauthorized
	}

	payloadStr := string(rawPayload)
	lastColon := strings.LastIndex(payloadStr, ":")
	if lastColon <= 0 {
		return "", ErrUnauthorized
	}
	expStr := payloadStr[lastColon+1:]
	rest := payloadStr[:lastColon]

	midColon := strings.LastIndex(rest, ":")
	if midColon <= 0 {
		return "", ErrUnauthorized
	}
	userID := rest[:midColon]
	tokenMediaID := rest[midColon+1:]

	if tokenMediaID != mediaID || userID == "" {
		return "", ErrUnauthorized
	}

	expUnix, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return "", ErrUnauthorized
	}
	if time.Now().UTC().Unix() > expUnix {
		return "", ErrUnauthorized
	}

	return userID, nil
}

func (s *Service) signPayload(encodedPayload string) string {
	return hex.EncodeToString(s.signPayloadBytes(encodedPayload))
}

func (s *Service) signPayloadBytes(encodedPayload string) []byte {
	mac := hmac.New(sha256.New, s.tokenSecret)
	_, _ = mac.Write([]byte(encodedPayload))
	return mac.Sum(nil)
}

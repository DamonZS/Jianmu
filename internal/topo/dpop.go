package topo

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

type proofJWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type proofHeader struct {
	Typ string   `json:"typ"`
	Alg string   `json:"alg"`
	JWK proofJWK `json:"jwk"`
}

type proofClaims struct {
	Htm string `json:"htm"`
	Htu string `json:"htu"`
	Iat int64  `json:"iat"`
	Jti string `json:"jti"`
	Ath string `json:"ath,omitempty"`
}

func (s *sdk) proof(method, htu, access string) (string, error) {
	key, err := s.dpopKey()
	if err != nil {
		return "", err
	}

	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", err
	}
	header := proofHeader{
		Typ: "dpop+jwt",
		Alg: "ES256",
		JWK: proofJWK{
			Kty: "EC",
			Crv: "P-256",
			X:   base64.RawURLEncoding.EncodeToString(key.PublicKey.X.FillBytes(make([]byte, 32))),
			Y:   base64.RawURLEncoding.EncodeToString(key.PublicKey.Y.FillBytes(make([]byte, 32))),
		},
	}
	claims := proofClaims{
		Htm: strings.ToUpper(method),
		Htu: htu,
		Iat: s.now().Unix(),
		Jti: base64.RawURLEncoding.EncodeToString(jti),
	}
	if access != "" {
		sum := sha256.Sum256([]byte(access))
		claims.Ath = base64.RawURLEncoding.EncodeToString(sum[:])
	}
	head, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(head) + "." + base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(signingInput))
	r, sig, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	sig.FillBytes(signature[32:])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// dpopKey creates and persists the key on first use, so a pre-login ack and
// the later start share one key.
func (s *sdk) dpopKey() (*ecdsa.PrivateKey, error) {
	if err := s.load(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	created := false
	if s.state.DPoPKey == "" {
		if err := s.ensureKeyLocked(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		created = true
	}
	encoded := s.state.DPoPKey
	s.mu.Unlock()
	if created {
		if err := s.persist(); err != nil {
			return nil, err
		}
	}
	return parseDPoPKey(encoded)
}

func parseDPoPKey(encoded string) (*ecdsa.PrivateKey, error) {
	der, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("topo: stored DPoP key is not valid base64")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, errors.New("topo: stored DPoP key does not parse")
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("topo: stored DPoP key is not a P-256 key")
	}
	return key, nil
}

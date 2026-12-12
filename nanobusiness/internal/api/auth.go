package api

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// jwks verifies the platform's RS256 access tokens. It caches the key set for a
// few minutes; a rotated key is picked up on the next refresh, which is the same
// behaviour the other modules have.
type jwks struct {
	url     string
	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

func newJWKS(url string) *jwks { return &jwks{url: url, keys: map[string]*rsa.PublicKey{}} }

func (j *jwks) key(kid string) (*rsa.PublicKey, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if time.Since(j.fetched) < 5*time.Minute {
		if k, ok := j.keys[kid]; ok {
			return k, nil
		}
	}
	if err := j.refresh(); err != nil {
		return nil, err
	}
	if k, ok := j.keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("kid %q not in the key set", kid)
}

func (j *jwks) refresh() error {
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Get(j.url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var body struct {
		Keys []struct {
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
			Kty string `json:"kty"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range body.Keys {
		if k.Kty != "RSA" {
			continue
		}
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: int(new(big.Int).SetBytes(eb).Int64())}
	}
	j.keys = keys
	j.fetched = time.Now()
	return nil
}

var errNoToken = errors.New("missing token")

// identity resolves the caller from the Authorization header. Only the user's
// subject is used: the module keeps its own organisation field.
// caller is requireUser's one identity source: the JWT in production, a fixed
// principal in a handler test.
func (s *server) caller(r *http.Request) (string, error) {
	if s.identityFn != nil {
		return s.identityFn(r)
	}
	return s.identity(r)
}

func (s *server) identity(r *http.Request) (string, error) {
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if raw == "" || s.keys == nil {
		return "", errNoToken
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return "", errNoToken
	}
	head, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", errNoToken
	}
	var h struct {
		Kid string `json:"kid"`
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(head, &h); err != nil || h.Alg != "RS256" {
		return "", errNoToken
	}
	key, err := s.keys.key(h.Kid)
	if err != nil {
		return "", err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", errNoToken
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return "", errNoToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", errNoToken
	}
	var claims struct {
		Sub string `json:"sub"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Sub == "" {
		return "", errNoToken
	}
	if claims.Exp > 0 && time.Now().Unix() > claims.Exp {
		return "", errNoToken
	}
	return "u:" + claims.Sub, nil
}

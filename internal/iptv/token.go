package iptv

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Play tokens carry the provider URL sealed with SECRET_KEY (the URL usually
// embeds the profile's username and password), the profile it was minted
// for, and an expiry. Because they authorize on their own, an HLS player, a
// <video> element, ExoPlayer or MPV can open them without an Authorization
// header.
const (
	playTokenAAD = "iptv:play-token"
	// streamTTL bounds how long one tune-in keeps working. Child playlists
	// and segments inherit their parent's expiry, so a long viewing session
	// does not need re-authorization mid-stream.
	streamTTL = 8 * time.Hour
)

// ErrBadToken reports a play or logo token that is malformed, forged,
// tampered with, or expired.
var ErrBadToken = errors.New("iptv: invalid or expired token")

type playClaims struct {
	UserID    int    `json:"u"`
	ProfileID string `json:"p"`
	URL       string `json:"r"`
	// Kind is "m3u8" for a playlist, otherwise the media container.
	Kind    string `json:"k,omitempty"`
	Expires int64  `json:"e"`
	// Entry marks the token a tune-in hands out, as opposed to the child
	// tokens a rewritten playlist carries.
	Entry bool `json:"n,omitempty"`
	// Device tuned in, so its previous channel can be let go (timeshift.go).
	Device string `json:"d,omitempty"`
}

type tokenCodec struct {
	cipher  Sealer
	logoKey []byte
}

func (c tokenCodec) mintPlay(claims playClaims) (string, error) {
	b, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	sealed, err := c.cipher.Encrypt(string(b), playTokenAAD)
	if err != nil {
		return "", err
	}
	// Encrypt returns enc:v1:<base64url>; the body alone is URL-safe.
	return strings.TrimPrefix(sealed, "enc:v1:"), nil
}

func (c tokenCodec) openPlay(token string, now time.Time) (playClaims, error) {
	if token == "" || len(token) > 8192 {
		return playClaims{}, ErrBadToken
	}
	plain, err := c.cipher.Decrypt("enc:v1:"+token, playTokenAAD)
	if err != nil {
		return playClaims{}, ErrBadToken
	}
	var claims playClaims
	if err := json.Unmarshal([]byte(plain), &claims); err != nil || claims.URL == "" {
		return playClaims{}, ErrBadToken
	}
	if now.Unix() > claims.Expires {
		return playClaims{}, ErrBadToken
	}
	return claims, nil
}

// Logo tokens are deterministic so browsers can cache logos across visits:
// base64url(logo URL) "." base64url(HMAC-SHA256). Provider logos are public
// images; the signature only stops the route from being an open proxy.
func (c tokenCodec) mintLogo(logoURL string) string {
	body := base64.RawURLEncoding.EncodeToString([]byte(logoURL))
	return body + "." + c.logoSig(body)
}

func (c tokenCodec) openLogo(token string) (string, error) {
	body, sig, ok := strings.Cut(token, ".")
	if !ok || len(token) > 8192 || !hmac.Equal([]byte(sig), []byte(c.logoSig(body))) {
		return "", ErrBadToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return "", ErrBadToken
	}
	return string(raw), nil
}

func (c tokenCodec) logoSig(body string) string {
	mac := hmac.New(sha256.New, c.logoKey)
	mac.Write([]byte("iptv-logo:"))
	mac.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:18])
}

// Sealer is the subset of internal/secret.Cipher the token codec uses.
type Sealer interface {
	Encrypt(plaintext, aad string) (string, error)
	Decrypt(ciphertext, aad string) (string, error)
}

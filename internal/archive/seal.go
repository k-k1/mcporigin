package archive

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

// A raw object is stored encrypted, so that a bucket made public by mistake serves nothing of it:
// sealMagic, a 12-byte nonce, then AES-256-GCM of the gzipped object with sealMagic as additional
// data.
const sealMagic = "MCPORAW1"

// KeySize is the length of the key of the raw form.
const KeySize = 32

// ParseKey reads the key as it is kept in a secret: 32 bytes in base64. Its error says nothing of
// the value.
func ParseKey(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != KeySize {
		return nil, errors.New("the raw key is not 32 bytes in base64")
	}
	return b, nil
}

// KeyID names a raw key without saying anything about it; "" for no key. The raw index keeps it,
// so that one archive is never sealed with two keys.
func KeyID(key []byte) string {
	if len(key) == 0 {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("mcporigin raw key id"))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

func gcm(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, errors.New("the raw key is not 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal encrypts a raw object. The nonce is derived from the key and the content, so that one object
// has one stored form, which a store can compare. The nonce is an HMAC cut to 96 bits, so two
// different objects share one only with negligible probability, not never.
func Seal(key, object []byte) ([]byte, error) {
	aead, err := gcm(key)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("mcporigin raw nonce\x00"))
	mac.Write(object)
	nonce := mac.Sum(nil)[:aead.NonceSize()]
	out := append([]byte(sealMagic), nonce...)
	return aead.Seal(out, nonce, object, []byte(sealMagic)), nil
}

// open returns the object of stored bytes, which may be a local copy that was never sealed.
func open(key, stored []byte) ([]byte, error) {
	if !IsSealed(stored) {
		return stored, nil
	}
	return Open(key, stored)
}

// IsSealed reports whether stored bytes have the form Seal makes.
func IsSealed(stored []byte) bool { return bytes.HasPrefix(stored, []byte(sealMagic)) }

// Open decrypts what Seal made. Bytes of any other form are refused, never returned as they are:
// a caller that restores a cache must not take plain data for a sealed one.
func Open(key, stored []byte) ([]byte, error) {
	rest, sealed := bytes.CutPrefix(stored, []byte(sealMagic))
	if !sealed {
		return nil, errors.New("not in the sealed form")
	}
	if key == nil {
		return nil, errors.New("encrypted: the raw key is needed")
	}
	aead, err := gcm(key)
	if err != nil {
		return nil, err
	}
	if len(rest) < aead.NonceSize() {
		return nil, errors.New("truncated")
	}
	out, err := aead.Open(nil, rest[:aead.NonceSize()], rest[aead.NonceSize():], []byte(sealMagic))
	if err != nil {
		return nil, errors.New("cannot be decrypted with this key")
	}
	return out, nil
}

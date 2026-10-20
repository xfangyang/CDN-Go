package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

const keyringPrefix = "enc:v1:"

var keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Keyring 显式注入且不允许明文降级；最多两把独立 AES-256 密钥。 / Keyring requires explicit keys and never falls back to plaintext.
type Keyring struct {
	active string
	keys   map[string]cipher.AEAD
	random io.Reader
}

// ActiveKeyID returns public key metadata, never key material. / M2-08 轮换进度只记录 key_id。
func (r *Keyring) ActiveKeyID() string {
	if r == nil {
		return ""
	}
	return r.active
}

func (r *Keyring) UsesActiveKey(encoded string) bool {
	return r != nil && strings.HasPrefix(encoded, keyringPrefix+r.active+":")
}

// NewKeyring 保留旧钥解密，只用当前钥加密。 / Encrypt only with the active key; retain the previous key for decryption.
func NewKeyring(active string, keys map[string][]byte) (*Keyring, error) {
	if !keyIDPattern.MatchString(active) || len(keys) < 1 || len(keys) > 2 {
		return nil, fmt.Errorf("keyring requires an active key and one or two AES-256 keys")
	}
	r := &Keyring{active: active, keys: make(map[string]cipher.AEAD, len(keys)), random: rand.Reader}
	for id, key := range keys {
		if !keyIDPattern.MatchString(id) || len(key) != 32 {
			return nil, fmt.Errorf("keyring contains invalid key metadata")
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, fmt.Errorf("initialize keyring cipher: %w", err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("initialize keyring GCM: %w", err)
		}
		r.keys[id] = aead
	}
	if r.keys[active] == nil {
		return nil, fmt.Errorf("active encryption key is missing")
	}
	return r, nil
}

// Seal 将用途/归属作为 AAD，防止跨行或跨用途替换密文。 / Bind ciphertext to its purpose and owner using authenticated data.
func (r *Keyring) Seal(purpose string, plaintext []byte) (string, error) {
	if r == nil || r.keys[r.active] == nil || purpose == "" || len(purpose) > 1024 {
		return "", fmt.Errorf("encryption requires a configured keyring and purpose")
	}
	aead := r.keys[r.active]
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(r.random, nonce); err != nil {
		return "", fmt.Errorf("generate encryption nonce: %w", err)
	}
	prefix := keyringPrefix + r.active + ":"
	sealed := aead.Seal(nonce, nonce, plaintext, []byte(prefix+purpose))
	return prefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Open 拒绝未知钥、损坏数据、明文及用途不符。 / Reject unknown keys, corrupt data, plaintext, and mismatched purposes.
func (r *Keyring) Open(purpose, encoded string) ([]byte, error) {
	if r == nil || purpose == "" || len(purpose) > 1024 || !strings.HasPrefix(encoded, keyringPrefix) {
		return nil, ErrInvalidCiphertext
	}
	id, data, ok := strings.Cut(strings.TrimPrefix(encoded, keyringPrefix), ":")
	aead := r.keys[id]
	if !ok || aead == nil {
		return nil, ErrInvalidCiphertext
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(data)
	if err != nil || len(raw) < aead.NonceSize()+aead.Overhead() {
		return nil, ErrInvalidCiphertext
	}
	nonce := raw[:aead.NonceSize()]
	plain, err := aead.Open(nil, nonce, raw[aead.NonceSize():], []byte(keyringPrefix+id+":"+purpose))
	if err != nil {
		return nil, ErrDecryptionFailed
	}
	return plain, nil
}

// LoadKeyringFile 只读取 0600 普通文件，不接受链接或宽权限。 / Load keys only from a regular 0600 file, never a symlink.
func LoadKeyringFile(path string) (_ *Keyring, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("encryption key file is unavailable")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 16384 {
		return nil, fmt.Errorf("encryption key file must be a bounded regular 0600 file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open encryption key file")
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("encryption key file changed while opening")
	}
	var config struct {
		Active string            `json:"active"`
		Keys   map[string][]byte `json:"keys"`
	}
	decoder := json.NewDecoder(io.LimitReader(f, 16385))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&config) != nil {
		return nil, fmt.Errorf("invalid encryption key file")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("unexpected data after encryption keys")
	}
	return NewKeyring(config.Active, config.Keys)
}

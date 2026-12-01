package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
)

// GenerateOpaqueToken возвращает случайный hex-токен: используется и для
// refresh-токенов сессии, и для OAuth-state.
func GenerateOpaqueToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate opaque token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// HashToken считает sha256 от токена. В БД хранится только хэш, поэтому её
// дамп не даёт ни действующих сессий, ни возможности подделать state.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Cipher шифрует токены провайдера перед записью в БД. AES-256-GCM: nonce
// генерируется на каждое шифрование и кладётся в начало результата, поэтому
// одинаковые токены дают разный шифротекст, а подмена значения в БД ломает
// проверку целостности вместо того, чтобы тихо расшифроваться во что-то иное.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher создаёт шифр из ключа в base64. Ключ обязан быть ровно 32 байта:
// AES-256 и никаких молчаливых понижений стойкости на коротком ключе.
func NewCipher(base64Key string) (*Cipher, error) {
	key, err := base64.StdEncoding.DecodeString(base64Key)
	if err != nil {
		return nil, fmt.Errorf("decode encryption key: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("encryption key must be 32 bytes, got %d", len(key))
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// Encrypt шифрует plaintext. Пустая строка отображается в nil, чтобы
// отсутствие токена оставалось NULL в БД, а не превращалось в шифротекст
// пустой строки.
func (c *Cipher) Encrypt(plaintext string) ([]byte, error) {
	if plaintext == "" {
		return nil, nil
	}

	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return c.aead.Seal(nonce, nonce, []byte(plaintext), nil), nil
}

// Decrypt расшифровывает значение из БД. Пустое значение (NULL) — не ошибка.
func (c *Cipher) Decrypt(ciphertext []byte) (string, error) {
	if len(ciphertext) == 0 {
		return "", nil
	}
	if len(ciphertext) < c.aead.NonceSize() {
		return "", ErrMalformedCiphertext
	}

	nonce, payload := ciphertext[:c.aead.NonceSize()], ciphertext[c.aead.NonceSize():]
	plaintext, err := c.aead.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(plaintext), nil
}

var ErrMalformedCiphertext = errors.New("malformed ciphertext")

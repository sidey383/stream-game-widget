package security

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func testCipher(t *testing.T) *Cipher {
	t.Helper()
	c, err := NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	return c
}

func TestCipherRoundTrip(t *testing.T) {
	c := testCipher(t)

	ciphertext, err := c.Encrypt("twitch-refresh-token")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if bytes.Contains(ciphertext, []byte("twitch-refresh-token")) {
		t.Fatal("ciphertext contains plaintext")
	}

	plaintext, err := c.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if plaintext != "twitch-refresh-token" {
		t.Fatalf("got %q, want %q", plaintext, "twitch-refresh-token")
	}
}

// Одинаковые токены обязаны давать разный шифротекст, иначе по БД видно, у
// каких привязок совпадают токены.
func TestCipherIsRandomized(t *testing.T) {
	c := testCipher(t)

	first, err := c.Encrypt("same")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	second, err := c.Encrypt("same")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if bytes.Equal(first, second) {
		t.Fatal("two encryptions of the same plaintext produced identical ciphertext")
	}
}

func TestCipherEmptyValueStaysEmpty(t *testing.T) {
	c := testCipher(t)

	ciphertext, err := c.Encrypt("")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if ciphertext != nil {
		t.Fatalf("got %v, want nil so the column stays NULL", ciphertext)
	}

	plaintext, err := c.Decrypt(nil)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if plaintext != "" {
		t.Fatalf("got %q, want empty string", plaintext)
	}
}

func TestCipherRejectsTamperedCiphertext(t *testing.T) {
	c := testCipher(t)

	ciphertext, err := c.Encrypt("twitch-access-token")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	ciphertext[len(ciphertext)-1] ^= 0xff

	if _, err := c.Decrypt(ciphertext); err == nil {
		t.Fatal("Decrypt accepted tampered ciphertext")
	}

	if _, err := c.Decrypt([]byte{1, 2, 3}); err == nil {
		t.Fatal("Decrypt accepted a value shorter than the nonce")
	}
}

func TestNewCipherRejectsShortKey(t *testing.T) {
	if _, err := NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 16))); err == nil {
		t.Fatal("NewCipher accepted a 16-byte key")
	}
	if _, err := NewCipher("not base64!"); err == nil {
		t.Fatal("NewCipher accepted a non-base64 key")
	}
}

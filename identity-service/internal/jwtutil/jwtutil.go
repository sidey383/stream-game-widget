package jwtutil

import (
	"crypto/rsa"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const issuer = "stream-game-widget/identity-service"

// AccessClaims несёт идентификатор пользователя и его права — и больше
// ничего. Изменяемое, но не нужное для авторизации (имя, привязки), читается
// по GET /auth/me, а не из подписанных клеймов.
//
// Права — исключение, сделанное осознанно: ради них и выбрана асимметричная
// подпись, чтобы сервисы платформы принимали решение офлайн, не дёргая
// identity на каждый запрос. Плата — отставание: отобранное право действует
// до истечения access-токена. Сам identity поэтому проверяет свои права по
// БД, а не по клейму (см. domain.PermissionAdmin).
type AccessClaims struct {
	Typ         string   `json:"typ"`
	Permissions []string `json:"perms,omitempty"`
	jwt.RegisteredClaims
}

// HasPermission сообщает, несёт ли токен указанное право. Сравнение точное:
// право — обычная строка, шаблонов нет.
func (c *AccessClaims) HasPermission(permission string) bool {
	return slices.Contains(c.Permissions, permission)
}

// UserID возвращает пользователя, которому выдан токен.
func (c *AccessClaims) UserID() (uuid.UUID, error) {
	id, err := uuid.Parse(c.Subject)
	if err != nil {
		return uuid.Nil, fmt.Errorf("parse subject: %w", err)
	}
	return id, nil
}

// Manager подписывает и проверяет access-токены. Ключи асимметричные (RS256):
// остальные сервисы платформы проверяют токены публичным ключом и не должны
// иметь возможности выпускать их сами.
type Manager struct {
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
	accessTTL  time.Duration
}

func NewManager(privateKeyPath, publicKeyPath string, accessTTL time.Duration) (*Manager, error) {
	privBytes, err := os.ReadFile(privateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	privKey, err := jwt.ParseRSAPrivateKeyFromPEM(privBytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}

	pubBytes, err := os.ReadFile(publicKeyPath)
	if err != nil {
		return nil, fmt.Errorf("read public key: %w", err)
	}
	pubKey, err := jwt.ParseRSAPublicKeyFromPEM(pubBytes)
	if err != nil {
		return nil, fmt.Errorf("parse public key: %w", err)
	}

	return &Manager{privateKey: privKey, publicKey: pubKey, accessTTL: accessTTL}, nil
}

func (m *Manager) AccessTTL() time.Duration {
	return m.accessTTL
}

func (m *Manager) IssueAccessToken(userID uuid.UUID, permissions []string) (string, error) {
	now := time.Now()
	claims := AccessClaims{
		Typ:         "access",
		Permissions: permissions,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			Issuer:    issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.accessTTL)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	return token.SignedString(m.privateKey)
}

func (m *Manager) ParseAccessToken(tokenStr string) (*AccessClaims, error) {
	claims := &AccessClaims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return m.publicKey, nil
	}, jwt.WithIssuer(issuer))
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	if claims.Typ != "access" {
		return nil, fmt.Errorf("not an access token")
	}
	return claims, nil
}

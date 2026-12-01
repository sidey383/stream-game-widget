package domain

import (
	"time"

	"github.com/google/uuid"
)

// Provider — внешний поставщик учётной записи. Сейчас поддерживается только
// Twitch, но пользователь идентифицируется локальным UUID именно ради того,
// чтобы добавление второго провайдера не трогало ничего, кроме этого списка
// и CHECK-ограничений в миграции.
type Provider string

const (
	ProviderTwitch Provider = "twitch"
)

func (p Provider) Valid() bool {
	switch p {
	case ProviderTwitch:
		return true
	default:
		return false
	}
}

// User — локальный профиль стримера, единственный носитель его личности в
// платформе. DisplayName заполняется из данных провайдера при первом входе и
// дальше принадлежит пользователю: последующие входы его не перезаписывают.
type User struct {
	ID          uuid.UUID
	DisplayName string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Identity — привязка профиля к аккаунту провайдера. Токены провайдера лежат
// здесь же: они относятся к конкретной привязке, а не к профилю, и исчезают
// вместе с ней.
type Identity struct {
	ID             int64
	UserID         uuid.UUID
	Provider       Provider
	ProviderUserID string
	ProviderLogin  string
	AccessToken    string
	RefreshToken   string
	TokenExpiresAt time.Time
	Scopes         []string
	LinkedAt       time.Time
	UpdatedAt      time.Time
}

// ProviderTokens — набор токенов провайдера, приходящий от него при обмене
// кода или при обновлении.
type ProviderTokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	Scopes       []string
}

type RefreshToken struct {
	TokenHash string
	UserID    uuid.UUID
	CreatedAt time.Time
	ExpiresAt time.Time
	Revoked   bool
}

// DefaultGroup — группа, в которую зачисляется каждый новый пользователь.
// Удалить её нельзя: без неё сломалась бы регистрация.
const DefaultGroup = "default"

// PermissionAdmin — право управлять группами и их правами. Проверяется самим
// identity, поэтому читается из БД, а не из клейма токена: администратора,
// у которого право только что отобрали, не должен спасать выданный ранее
// токен.
const PermissionAdmin = "identity.admin"

// Group — именованный набор прав. Наследования между группами нет: права
// пользователя это объединение прав всех его групп, и ничего больше.
type Group struct {
	Name        string
	Description string
	Permissions []string
	CreatedAt   time.Time
}

// Access — итоговые права пользователя вместе с группами, из которых они
// сложились.
type Access struct {
	UserID      uuid.UUID
	Groups      []string
	Permissions []string
}

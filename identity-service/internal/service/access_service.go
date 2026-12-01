package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/game-alerts/identity-service/internal/domain"
	"github.com/game-alerts/identity-service/internal/repository"
)

var (
	ErrInvalidGroupName  = errors.New("invalid group name")
	ErrInvalidPermission = errors.New("invalid permission")
	ErrGroupExists       = errors.New("group already exists")
	ErrGroupProtected    = errors.New("group cannot be deleted")
	ErrUnknownGroup      = repository.ErrUnknownGroup
)

// groupNamePattern ограничивает имя группы: оно попадает в путь URL, и
// вольные имена пришлось бы экранировать в каждом вызывающем клиенте.
var groupNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// maxPermissionLength — потолок длины права. Само право остаётся обычной
// строкой без справочника, но неограниченная строка в первичном ключе
// упирается в лимит размера индекса.
const maxPermissionLength = 128

// AccessService управляет группами и правами. Права выдаются только через
// группы: персональных прав в обход групп нет, разовая выдача оформляется
// группой на одного человека.
type AccessService struct {
	groups *repository.GroupRepo
	users  *repository.UserRepo
	log    *slog.Logger
}

func NewAccessService(groups *repository.GroupRepo, users *repository.UserRepo, log *slog.Logger) *AccessService {
	return &AccessService{groups: groups, users: users, log: log}
}

func (s *AccessService) ListGroups(ctx context.Context) ([]domain.Group, error) {
	return s.groups.List(ctx)
}

func (s *AccessService) CreateGroup(ctx context.Context, name, description string) (*domain.Group, error) {
	name = strings.TrimSpace(name)
	if !groupNamePattern.MatchString(name) {
		return nil, ErrInvalidGroupName
	}

	group, err := s.groups.Create(ctx, name, strings.TrimSpace(description))
	if err != nil {
		if errors.Is(err, repository.ErrDuplicate) {
			return nil, ErrGroupExists
		}
		return nil, fmt.Errorf("create group: %w", err)
	}
	s.log.Info("group created", "group", name)
	return group, nil
}

func (s *AccessService) DeleteGroup(ctx context.Context, name string) error {
	if name == domain.DefaultGroup {
		return ErrGroupProtected
	}

	if err := s.groups.Delete(ctx, name); err != nil {
		return err
	}
	s.log.Info("group deleted", "group", name)
	return nil
}

// SetGroupPermissions заменяет набор прав группы целиком.
func (s *AccessService) SetGroupPermissions(ctx context.Context, name string, permissions []string) (*domain.Group, error) {
	cleaned, err := normalizePermissions(permissions)
	if err != nil {
		return nil, err
	}

	if err := s.groups.ReplacePermissions(ctx, name, cleaned); err != nil {
		return nil, err
	}
	s.log.Info("group permissions replaced", "group", name, "permissions", len(cleaned))

	return s.groups.Get(ctx, name)
}

// UserAccess отдаёт группы пользователя и сложившиеся из них права.
func (s *AccessService) UserAccess(ctx context.Context, userID uuid.UUID) (*domain.Access, error) {
	// Без этой проверки несуществующий пользователь выглядел бы как
	// существующий, но без единой группы.
	if _, err := s.users.GetByID(ctx, userID); err != nil {
		return nil, err
	}
	return s.userAccess(ctx, userID)
}

// SetUserGroups заменяет членство пользователя целиком.
func (s *AccessService) SetUserGroups(ctx context.Context, userID uuid.UUID, groups []string) (*domain.Access, error) {
	cleaned := normalizeGroups(groups)

	if err := s.groups.ReplaceUserGroups(ctx, userID, cleaned); err != nil {
		return nil, err
	}
	s.log.Info("user groups replaced", "user_id", userID, "groups", cleaned)

	return s.userAccess(ctx, userID)
}

// EffectivePermissions — права, которые зашиваются в access-токен при выдаче
// и обновлении.
func (s *AccessService) EffectivePermissions(ctx context.Context, userID uuid.UUID) ([]string, error) {
	return s.groups.EffectivePermissions(ctx, userID)
}

// HasPermission проверяет право по базе, а не по клейму токена: свои
// собственные админские эндпоинты identity защищает актуальным состоянием, а
// не тем, что было верно в момент выдачи токена.
func (s *AccessService) HasPermission(ctx context.Context, userID uuid.UUID, permission string) (bool, error) {
	return s.groups.HasPermission(ctx, userID, permission)
}

func (s *AccessService) userAccess(ctx context.Context, userID uuid.UUID) (*domain.Access, error) {
	groups, err := s.groups.ListUserGroups(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list user groups: %w", err)
	}
	permissions, err := s.groups.EffectivePermissions(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list effective permissions: %w", err)
	}
	return &domain.Access{UserID: userID, Groups: groups, Permissions: permissions}, nil
}

// normalizePermissions чистит и схлопывает набор прав: дубликаты в нём
// упёрлись бы в первичный ключ (group_name, permission) и превратили бы
// безобидную опечатку админа в 500.
func normalizePermissions(permissions []string) ([]string, error) {
	cleaned := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		permission = strings.TrimSpace(permission)
		if permission == "" || len(permission) > maxPermissionLength || strings.ContainsAny(permission, " \t\n") {
			return nil, ErrInvalidPermission
		}
		if !slices.Contains(cleaned, permission) {
			cleaned = append(cleaned, permission)
		}
	}
	slices.Sort(cleaned)
	return cleaned, nil
}

// normalizeGroups схлопывает дубликаты по той же причине. Существование групп
// не проверяется здесь — за это отвечает внешний ключ, и проверка в коде
// была бы гонкой с параллельным удалением группы.
func normalizeGroups(groups []string) []string {
	cleaned := make([]string, 0, len(groups))
	for _, group := range groups {
		group = strings.TrimSpace(group)
		if group == "" || slices.Contains(cleaned, group) {
			continue
		}
		cleaned = append(cleaned, group)
	}
	slices.Sort(cleaned)
	return cleaned
}

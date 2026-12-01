package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/game-alerts/identity-service/internal/domain"
)

// ErrUnknownGroup — в наборе групп пользователя оказалась несуществующая.
// Отдельно от ErrNotFound: 404 про пользователя и 404 про группу — разные
// сообщения для того, кто правит доступы.
var ErrUnknownGroup = errors.New("unknown group")

type GroupRepo struct {
	db *pgxpool.Pool
}

func NewGroupRepo(db *pgxpool.Pool) *GroupRepo {
	return &GroupRepo{db: db}
}

// groupColumns собирает права группы прямо в выборке: групп немного, а
// отдельный запрос за правами на каждую превратил бы список групп в N+1.
const groupColumns = `g.name, g.description, g.created_at,
	COALESCE(array_agg(gp.permission ORDER BY gp.permission)
	         FILTER (WHERE gp.permission IS NOT NULL), '{}'::text[]) AS permissions`

func (r *GroupRepo) List(ctx context.Context) ([]domain.Group, error) {
	rows, err := r.db.Query(ctx,
		`SELECT `+groupColumns+`
		 FROM groups g
		 LEFT JOIN group_permissions gp ON gp.group_name = g.name
		 GROUP BY g.name, g.description, g.created_at
		 ORDER BY g.name`,
	)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	defer rows.Close()

	groups := make([]domain.Group, 0)
	for rows.Next() {
		var g domain.Group
		if err := rows.Scan(&g.Name, &g.Description, &g.CreatedAt, &g.Permissions); err != nil {
			return nil, fmt.Errorf("scan group: %w", err)
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

func (r *GroupRepo) Get(ctx context.Context, name string) (*domain.Group, error) {
	row := r.db.QueryRow(ctx,
		`SELECT `+groupColumns+`
		 FROM groups g
		 LEFT JOIN group_permissions gp ON gp.group_name = g.name
		 WHERE g.name = $1
		 GROUP BY g.name, g.description, g.created_at`,
		name,
	)
	var g domain.Group
	if err := row.Scan(&g.Name, &g.Description, &g.CreatedAt, &g.Permissions); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get group: %w", err)
	}
	return &g, nil
}

func (r *GroupRepo) Create(ctx context.Context, name, description string) (*domain.Group, error) {
	var g domain.Group
	err := r.db.QueryRow(ctx,
		`INSERT INTO groups (name, description) VALUES ($1, $2)
		 RETURNING name, description, created_at`,
		name, description,
	).Scan(&g.Name, &g.Description, &g.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrDuplicate
		}
		return nil, fmt.Errorf("create group: %w", err)
	}
	g.Permissions = []string{}
	return &g, nil
}

// Delete удаляет группу; её права и членство в ней уходят каскадом.
func (r *GroupRepo) Delete(ctx context.Context, name string) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM groups WHERE name = $1`, name)
	if err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ReplacePermissions заменяет набор прав группы целиком в одной транзакции:
// иначе между удалением старых и вставкой новых существовал бы момент, когда
// группа не даёт ничего, и параллельный запрос увидел бы пользователей без
// прав.
func (r *GroupRepo) ReplacePermissions(ctx context.Context, name string, permissions []string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// Без явной проверки замена прав несуществующей группы прошла бы молча:
	// DELETE не тронул бы ни строки, а INSERT ... SELECT с пустым набором
	// тоже ничего бы не сделал.
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM groups WHERE name = $1)`, name).Scan(&exists); err != nil {
		return fmt.Errorf("check group exists: %w", err)
	}
	if !exists {
		return ErrNotFound
	}

	if _, err := tx.Exec(ctx, `DELETE FROM group_permissions WHERE group_name = $1`, name); err != nil {
		return fmt.Errorf("clear group permissions: %w", err)
	}
	if len(permissions) > 0 {
		_, err := tx.Exec(ctx,
			`INSERT INTO group_permissions (group_name, permission) SELECT $1, unnest($2::text[])`,
			name, permissions,
		)
		if err != nil {
			return fmt.Errorf("insert group permissions: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

func (r *GroupRepo) ListUserGroups(ctx context.Context, userID uuid.UUID) ([]string, error) {
	rows, err := r.db.Query(ctx,
		`SELECT group_name FROM user_groups WHERE user_id = $1 ORDER BY group_name`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list user groups: %w", err)
	}
	defer rows.Close()

	groups := make([]string, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan user group: %w", err)
		}
		groups = append(groups, name)
	}
	return groups, rows.Err()
}

// ReplaceUserGroups заменяет членство пользователя целиком. Возвращает
// ErrNotFound, если нет самого пользователя, и ErrUnknownGroup, если в наборе
// оказалась несуществующая группа.
func (r *GroupRepo) ReplaceUserGroups(ctx context.Context, userID uuid.UUID, groups []string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists); err != nil {
		return fmt.Errorf("check user exists: %w", err)
	}
	if !exists {
		return ErrNotFound
	}

	if _, err := tx.Exec(ctx, `DELETE FROM user_groups WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("clear user groups: %w", err)
	}
	if len(groups) > 0 {
		_, err := tx.Exec(ctx,
			`INSERT INTO user_groups (user_id, group_name) SELECT $1, unnest($2::text[])`,
			userID, groups,
		)
		if err != nil {
			// Пользователя мы уже проверили, значит нарушен внешний ключ на
			// groups — в наборе несуществующая группа.
			if isForeignKeyViolation(err) {
				return ErrUnknownGroup
			}
			return fmt.Errorf("insert user groups: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// EffectivePermissions — объединение прав всех групп пользователя.
func (r *GroupRepo) EffectivePermissions(ctx context.Context, userID uuid.UUID) ([]string, error) {
	rows, err := r.db.Query(ctx,
		`SELECT DISTINCT gp.permission
		 FROM user_groups ug
		 JOIN group_permissions gp ON gp.group_name = ug.group_name
		 WHERE ug.user_id = $1
		 ORDER BY 1`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list effective permissions: %w", err)
	}
	defer rows.Close()

	permissions := make([]string, 0)
	for rows.Next() {
		var permission string
		if err := rows.Scan(&permission); err != nil {
			return nil, fmt.Errorf("scan permission: %w", err)
		}
		permissions = append(permissions, permission)
	}
	return permissions, rows.Err()
}

// HasPermission проверяет одно право, не вычитывая весь набор: этот запрос
// выполняется на каждом обращении к админским эндпоинтам.
func (r *GroupRepo) HasPermission(ctx context.Context, userID uuid.UUID, permission string) (bool, error) {
	var has bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS(
		     SELECT 1 FROM user_groups ug
		     JOIN group_permissions gp ON gp.group_name = ug.group_name
		     WHERE ug.user_id = $1 AND gp.permission = $2)`,
		userID, permission,
	).Scan(&has)
	if err != nil {
		return false, fmt.Errorf("check permission: %w", err)
	}
	return has, nil
}

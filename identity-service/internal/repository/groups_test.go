package repository

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/game-alerts/identity-service/internal/domain"
)

// Регистрация обязана зачислять пользователя в default — это инвариант, а не
// отдельный шаг, который обычно успевает выполниться.
func TestRegistrationJoinsDefaultGroup(t *testing.T) {
	pool, cipher := testPool(t)
	ctx := context.Background()

	accounts := NewAccountRepo(pool, cipher)
	groups := NewGroupRepo(pool)

	user, err := accounts.CreateUserWithIdentity(ctx, "Sidey383", domain.ProviderTwitch, "123456789", "sidey383", testTokens())
	if err != nil {
		t.Fatalf("CreateUserWithIdentity: %v", err)
	}

	names, err := groups.ListUserGroups(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListUserGroups: %v", err)
	}
	if !slices.Equal(names, []string{domain.DefaultGroup}) {
		t.Fatalf("got %v, want [%s]", names, domain.DefaultGroup)
	}
}

func TestGroupLifecycle(t *testing.T) {
	pool, _ := testPool(t)
	ctx := context.Background()

	groups := NewGroupRepo(pool)

	created, err := groups.Create(ctx, "streamer", "Обычный стример")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Name != "streamer" || len(created.Permissions) != 0 {
		t.Fatalf("got %+v", created)
	}

	if _, err := groups.Create(ctx, "streamer", ""); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("got %v, want ErrDuplicate", err)
	}

	if err := groups.ReplacePermissions(ctx, "streamer", []string{"widgets.manage", "alerts.configure"}); err != nil {
		t.Fatalf("ReplacePermissions: %v", err)
	}
	group, err := groups.Get(ctx, "streamer")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !slices.Equal(group.Permissions, []string{"alerts.configure", "widgets.manage"}) {
		t.Fatalf("got %v", group.Permissions)
	}

	// Замена — именно замена, а не добавление.
	if err := groups.ReplacePermissions(ctx, "streamer", []string{"widgets.manage"}); err != nil {
		t.Fatalf("ReplacePermissions: %v", err)
	}
	group, err = groups.Get(ctx, "streamer")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !slices.Equal(group.Permissions, []string{"widgets.manage"}) {
		t.Fatalf("got %v, want the set replaced", group.Permissions)
	}

	// Пустой набор допустим: группа без прав это осмысленное состояние.
	if err := groups.ReplacePermissions(ctx, "streamer", nil); err != nil {
		t.Fatalf("ReplacePermissions with empty set: %v", err)
	}

	// Замена прав у несуществующей группы не должна проходить молча.
	if err := groups.ReplacePermissions(ctx, "ghost", []string{"a"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}

	all, err := groups.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 2 || all[0].Name != domain.DefaultGroup || all[1].Name != "streamer" {
		t.Fatalf("got %+v", all)
	}

	if err := groups.Delete(ctx, "streamer"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := groups.Delete(ctx, "streamer"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestEffectivePermissionsUnionOfGroups(t *testing.T) {
	pool, cipher := testPool(t)
	ctx := context.Background()

	accounts := NewAccountRepo(pool, cipher)
	groups := NewGroupRepo(pool)

	user, err := accounts.CreateUserWithIdentity(ctx, "Sidey383", domain.ProviderTwitch, "123456789", "sidey383", testTokens())
	if err != nil {
		t.Fatalf("CreateUserWithIdentity: %v", err)
	}

	for name, permissions := range map[string][]string{
		domain.DefaultGroup: {"widgets.view"},
		"streamer":          {"widgets.manage", "widgets.view"},
		"beta":              {"widgets.beta"},
	} {
		if name != domain.DefaultGroup {
			if _, err := groups.Create(ctx, name, ""); err != nil {
				t.Fatalf("Create %s: %v", name, err)
			}
		}
		if err := groups.ReplacePermissions(ctx, name, permissions); err != nil {
			t.Fatalf("ReplacePermissions %s: %v", name, err)
		}
	}

	if err := groups.ReplaceUserGroups(ctx, user.ID, []string{domain.DefaultGroup, "streamer", "beta"}); err != nil {
		t.Fatalf("ReplaceUserGroups: %v", err)
	}

	permissions, err := groups.EffectivePermissions(ctx, user.ID)
	if err != nil {
		t.Fatalf("EffectivePermissions: %v", err)
	}
	// widgets.view есть в двух группах и обязано схлопнуться в одно.
	want := []string{"widgets.beta", "widgets.manage", "widgets.view"}
	if !slices.Equal(permissions, want) {
		t.Fatalf("got %v, want %v", permissions, want)
	}

	has, err := groups.HasPermission(ctx, user.ID, "widgets.manage")
	if err != nil || !has {
		t.Fatalf("HasPermission(widgets.manage) = %v, %v", has, err)
	}
	has, err = groups.HasPermission(ctx, user.ID, "widgets.delete")
	if err != nil || has {
		t.Fatalf("HasPermission(widgets.delete) = %v, %v", has, err)
	}

	// Удаление группы забирает и её права у пользователя.
	if err := groups.Delete(ctx, "beta"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	permissions, err = groups.EffectivePermissions(ctx, user.ID)
	if err != nil {
		t.Fatalf("EffectivePermissions: %v", err)
	}
	if slices.Contains(permissions, "widgets.beta") {
		t.Fatalf("got %v, want no permissions from the deleted group", permissions)
	}
}

func TestReplaceUserGroupsRejectsUnknownGroup(t *testing.T) {
	pool, cipher := testPool(t)
	ctx := context.Background()

	accounts := NewAccountRepo(pool, cipher)
	groups := NewGroupRepo(pool)

	user, err := accounts.CreateUserWithIdentity(ctx, "Sidey383", domain.ProviderTwitch, "123456789", "sidey383", testTokens())
	if err != nil {
		t.Fatalf("CreateUserWithIdentity: %v", err)
	}

	err = groups.ReplaceUserGroups(ctx, user.ID, []string{domain.DefaultGroup, "ghost"})
	if !errors.Is(err, ErrUnknownGroup) {
		t.Fatalf("got %v, want ErrUnknownGroup", err)
	}

	// Транзакция обязана откатиться целиком: наполовину применённая замена
	// оставила бы пользователя без групп из-за опечатки в одном имени.
	names, err := groups.ListUserGroups(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListUserGroups: %v", err)
	}
	if !slices.Equal(names, []string{domain.DefaultGroup}) {
		t.Fatalf("got %v, want the previous membership intact", names)
	}

	if err := groups.ReplaceUserGroups(ctx, uuid.New(), []string{domain.DefaultGroup}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

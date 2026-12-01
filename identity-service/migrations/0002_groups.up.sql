-- Группы и права.
--
-- Наследования между группами нет: права пользователя — это объединение прав
-- всех его групп, и ничего больше. Персональных прав в обход групп тоже нет —
-- разовая выдача оформляется группой на одного человека. Одно правило вместо
-- двух источников истины, которые пришлось бы складывать в каждом запросе.

CREATE TABLE IF NOT EXISTS groups (
    name        TEXT        PRIMARY KEY,
    description TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Право — обычная строка без справочника: набор прав задают сервисы
-- платформы, и требовать от identity знать их заранее означало бы миграцию
-- на каждую новую фичу в соседнем сервисе.
CREATE TABLE IF NOT EXISTS group_permissions (
    group_name TEXT        NOT NULL REFERENCES groups (name) ON DELETE CASCADE ON UPDATE CASCADE,
    permission TEXT        NOT NULL,
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (group_name, permission)
);

CREATE TABLE IF NOT EXISTS user_groups (
    user_id    UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    group_name TEXT        NOT NULL REFERENCES groups (name) ON DELETE CASCADE ON UPDATE CASCADE,
    added_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, group_name)
);

-- Первичный ключ покрывает выборку «группы пользователя»; этот индекс нужен
-- для обратной — «кто состоит в группе» и каскадного удаления группы.
CREATE INDEX IF NOT EXISTS idx_user_groups_group ON user_groups (group_name);

INSERT INTO groups (name, description)
VALUES ('default', 'Выдаётся каждому новому пользователю')
ON CONFLICT (name) DO NOTHING;

-- Пользователи, заведённые до появления групп, тоже должны попасть в default:
-- иначе «каждый пользователь состоит в default» перестало бы быть правдой
-- ровно для тех, кто зарегистрировался раньше всех.
INSERT INTO user_groups (user_id, group_name)
SELECT id, 'default' FROM users
ON CONFLICT DO NOTHING;

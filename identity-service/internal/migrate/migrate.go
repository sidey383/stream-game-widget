package migrate

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/jackc/pgx/v5/stdlib"

	migrations "github.com/game-alerts/identity-service/migrations"
)

// slogAdapter отдаёт внутренние логи golang-migrate в slog на уровне debug —
// чтобы они появлялись только при LOG_LEVEL=debug.
type slogAdapter struct {
	log *slog.Logger
}

func (a slogAdapter) Printf(format string, v ...any) {
	a.log.Debug(strings.TrimSuffix(fmt.Sprintf(format, v...), "\n"))
}

func (a slogAdapter) Verbose() bool { return true }

// Run применяет все неприменённые миграции, вшитые в пакет migrations.
// Открывает собственное короткоживущее соединение через database/sql: драйвер
// миграций работает с *sql.DB, и незачем тащить его в основной пул pgx,
// которым пользуется приложение.
func Run(dsn string, log *slog.Logger) error {
	log = log.With("component", "migrate")

	migDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open migration connection: %w", err)
	}
	defer migDB.Close()

	source, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("load migration source: %w", err)
	}

	driver, err := pgxmigrate.WithInstance(migDB, &pgxmigrate.Config{})
	if err != nil {
		return fmt.Errorf("create migration driver: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", source, "pgx5", driver)
	if err != nil {
		return fmt.Errorf("create migrator: %w", err)
	}
	m.Log = slogAdapter{log: log}

	fromVersion, dirty, err := currentVersion(m)
	if err != nil {
		return fmt.Errorf("read current version: %w", err)
	}
	if dirty {
		log.Warn("database schema is marked dirty from a previous failed migration", "version", fromVersion)
	}

	log.Info("applying pending migrations", "current_version", fromVersion)
	start := time.Now()

	if err := m.Up(); err != nil {
		if errors.Is(err, migrate.ErrNoChange) {
			log.Info("schema already up to date", "version", fromVersion)
			return nil
		}
		log.Error("migration failed", "err", err, "from_version", fromVersion)
		return fmt.Errorf("apply migrations: %w", err)
	}

	toVersion, _, err := currentVersion(m)
	if err != nil {
		return fmt.Errorf("read resulting version: %w", err)
	}
	log.Info("migrations applied", "from_version", fromVersion, "to_version", toVersion, "took", time.Since(start))

	return nil
}

func currentVersion(m *migrate.Migrate) (version int, dirty bool, err error) {
	v, dirty, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return int(v), dirty, nil
}

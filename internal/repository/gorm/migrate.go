package gorm

import (
	"crypto/rand"
	"embed"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// SchemaVersion is the model set this binary understands. It is stored in the
// database's PRAGMA user_version so /healthz reports what is on disk, and an
// older binary refuses a newer database.
const SchemaVersion = 8

//go:embed migrations/*.sql
var migrationFS embed.FS

var allModels = []any{
	&Workspace{},
	&PendingSignup{},
	&ServerSecret{},
	&User{},
	&Session{},
	&APIToken{},
	&Team{},
	&TeamMembership{},
	&Project{},
	&Entry{},
	&Plan{},
	&Vacation{},
	&UserWeekHours{},
	&AuditLog{},
	&OAuthClient{},
	&OAuthCode{},
	&OAuthAccessToken{},
	&OAuthRefreshToken{},
	&OAuthDeviceCode{},
}

// AllModels returns a slice of all GORM persistence models.
func AllModels() []any {
	return allModels
}

// CurrentSchemaVersion returns the schema version recorded in PRAGMA user_version.
func CurrentSchemaVersion(db *gorm.DB) (int, error) {
	var version int
	if err := db.Raw("PRAGMA user_version").Row().Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

// Migrate checks PRAGMA user_version, refuses databases written by a newer schema,
// runs AutoMigrate for all models, executes all embedded migration SQL scripts,
// ensures the server-wide HMAC secret exists, and records SchemaVersion.
func Migrate(db *gorm.DB) error {
	version, err := CurrentSchemaVersion(db)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version > SchemaVersion {
		return fmt.Errorf("database schema %d is newer than this binary (%d)", version, SchemaVersion)
	}

	if err := db.AutoMigrate(allModels...); err != nil {
		return fmt.Errorf("automigrate: %w", err)
	}

	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read migrations directory: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		content, err := migrationFS.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return fmt.Errorf("read migration %s: %w", entry.Name(), err)
		}
		sqlStr := strings.TrimSpace(string(content))
		if sqlStr == "" {
			continue
		}
		if err := db.Exec(sqlStr).Error; err != nil {
			return fmt.Errorf("exec migration %s: %w", entry.Name(), err)
		}
	}

	// Ensure server-wide HMAC secret exists (ID = 1)
	var secret ServerSecret
	if err := db.First(&secret, 1).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			buf := make([]byte, 32)
			if _, err := rand.Read(buf); err != nil {
				return fmt.Errorf("generate hmac secret: %w", err)
			}
			if err := db.Create(&ServerSecret{ID: 1, Secret: buf}).Error; err != nil {
				return fmt.Errorf("create server secret: %w", err)
			}
		} else {
			return fmt.Errorf("find server secret: %w", err)
		}
	}

	if version != SchemaVersion {
		if err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)).Error; err != nil {
			return fmt.Errorf("write schema version: %w", err)
		}
	}

	return nil
}

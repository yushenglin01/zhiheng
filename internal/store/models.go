package store

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
)

type User struct {
	SSOIssuer            string `json:"-" gorm:"column:sso_issuer"`
	SSOSubject           string `json:"-" gorm:"column:sso_subject"`
	core.Actor           `gorm:"embedded"`
	Password             string     `json:"-"`
	Failures             int        `json:"-"`
	LockedUntil          *time.Time `json:"-"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}
type Session struct {
	Issuer               string `json:"-"`
	ID                   string
	UserID               int64
	Revision             int64
	ExpiresAt, CreatedAt time.Time
}
type Setting struct {
	Key   string `gorm:"primaryKey"`
	Value string
}
type PGConnection struct {
	ID        int64     `json:"id"`
	Alias     string    `json:"alias"`
	Name      string    `json:"name"`
	Target    string    `json:"target"`
	Endpoint  string    `json:"-"`
	Login     string    `json:"login"`
	Secret    []byte    `json:"-"`
	Active    bool      `json:"active"`
	Revision  int64     `json:"revision"`
	CreatedBy int64     `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (PGConnection) TableName() string { return "pg_connections" }

type Source struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	Kind           string     `json:"kind"`
	Connection     string     `json:"-"`
	Columns        string     `json:"-"`
	Draft          string     `json:"-"`
	Revision       int64      `json:"revision"`
	CurrentID      int64      `json:"currentId"`
	SnapshotID     int64      `json:"-"`
	LastReadAt     *time.Time `json:"lastReadAt,omitempty"`
	WarnHours      int        `json:"warnHours"`
	StopHours      int        `json:"stopHours"`
	RefreshMinutes int        `json:"refreshMinutes"`
	RefreshDue     *time.Time `json:"refreshDue"`
	CreatedBy      int64      `json:"-"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}
type Snapshot struct {
	ID        int64
	SourceID  int64
	Payload   []byte
	RowCount  int
	Checksum  string
	CreatedAt time.Time
}
type Release struct {
	ID            int64     `json:"id"`
	SourceID      int64     `json:"sourceId"`
	SnapshotID    int64     `json:"-"`
	PreviousID    int64     `json:"previousId"`
	Spec          string    `json:"-"`
	Phase         string    `json:"phase"`
	Kind          string    `json:"kind"`
	Detail        string    `json:"detail"`
	StartDay      string    `json:"startDay"`
	EndDay        string    `json:"endDay"`
	ActorID       int64     `json:"actorId"`
	ActorRevision int64     `json:"-"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}
type Event struct {
	ID        int64     `json:"id"`
	ActorID   int64     `json:"actorId"`
	ActorName string    `json:"actorName"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	Outcome   string    `json:"outcome"`
	RequestID string    `json:"requestId"`
	CreatedAt time.Time `json:"createdAt"`
}
type Conversation struct {
	ID        int64     `json:"id"`
	SourceID  int64     `json:"sourceId"`
	OwnerID   int64     `json:"-"`
	Revision  int64     `json:"-"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type Message struct {
	ID             int64     `json:"id"`
	ConversationID int64     `json:"conversationId"`
	Question       string    `json:"question"`
	Answer         string    `json:"answer"`
	Plan           string    `json:"-"`
	ReleaseID      int64     `json:"version"`
	CreatedAt      time.Time `json:"createdAt"`
}
type Document struct {
	PageCount int       `json:"pageCount,omitempty"`
	Managed   bool      `json:"managed,omitempty"`
	Retired   bool      `json:"-"`
	ID        int64     `json:"id"`
	OwnerID   int64     `json:"ownerId"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Dept      string    `json:"department"`
	Level     string    `json:"level"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type Card struct {
	ID, OwnerID, Revision, SourceID, ReleaseID int64
	Title, Layout, Plan                        string
	Days                                       int
	CreatedAt, UpdatedAt                       time.Time
}

type Report struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	SourceID   int64     `json:"sourceId"`
	Plan       string    `json:"-"`
	Days       int       `json:"days"`
	Recipients string    `json:"-"`
	OwnerID    int64     `json:"ownerId"`
	Revision   int64     `json:"revision"`
	Scheduled  bool      `json:"scheduled"`
	RunTime    string    `json:"runTime"`
	Frequency  string    `json:"frequency"`
	RunDay     int       `json:"runDay"`
	WindowMode string    `json:"windowMode"`
	LastDate   string    `json:"lastDate"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}
type Delivery struct {
	ID           int64      `json:"id"`
	ReportID     int64      `json:"reportId"`
	Revision     int64      `json:"revision"`
	UserID       int64      `json:"userId"`
	UserRevision int64      `json:"-"`
	Day          string     `json:"day"`
	Status       string     `json:"status"`
	Detail       string     `json:"detail"`
	Result       string     `json:"-"`
	Attempts     int        `json:"attempts"`
	RetryAt      *time.Time `json:"retryAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}
type Task struct {
	ReleaseID  *int64    `json:"releaseId,omitempty"`
	Plan       string    `json:"-"`
	DocumentID *int64    `json:"documentId,omitempty"`
	ID         int64     `json:"id"`
	Title      string    `json:"title"`
	OwnerID    int64     `json:"ownerId"`
	AssigneeID int64     `json:"assigneeId"`
	Dept       string    `json:"department"`
	Body       string    `json:"body"`
	Result     string    `json:"result"`
	Comment    string    `json:"comment"`
	Stage      string    `json:"stage"`
	Revision   int64     `json:"revision"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}
type TaskEvent struct {
	ID        int64     `json:"id"`
	TaskID    int64     `json:"taskId"`
	Revision  int64     `json:"revision"`
	ActorID   int64     `json:"actorId"`
	Body      string    `json:"body"`
	Action    string    `json:"action"`
	CreatedAt time.Time `json:"createdAt"`
}

//go:embed migrations/*.sql
var migrations embed.FS

func Open(ctx context.Context, dsn string) (*gorm.DB, error) {
	return OpenSpace(ctx, dsn, 0)
}
func OpenSpace(ctx context.Context, dsn string, space int64) (*gorm.DB, error) {
	if space < 0 || space > SpaceSlots {
		return nil, errors.New("invalid workspace")
	}
	cfg, e := pgx.ParseConfig(dsn)
	if e != nil {
		return nil, errors.New("invalid database configuration")
	}
	cfg.DialFunc = netpolicy.DialContext
	cfg.ConnectTimeout = 5 * time.Second
	if space != 0 {
		cfg.RuntimeParams["search_path"] = SpaceSchema(space)
	}
	cfg.RuntimeParams["timezone"] = "UTC"
	cfg.RuntimeParams["statement_timeout"] = "20000"
	cfg.RuntimeParams["idle_in_transaction_session_timeout"] = "25000"
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	db, e := gorm.Open(postgres.New(postgres.Config{Conn: stdlib.OpenDB(*cfg)}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), TranslateError: true})
	if e != nil {
		return nil, errors.New("cannot open platform database")
	}
	raw, e := db.DB()
	if e != nil {
		return nil, e
	}
	raw.SetMaxOpenConns(25)
	raw.SetMaxIdleConns(24)
	if space > 0 {
		raw.SetMaxOpenConns(7)
		raw.SetMaxIdleConns(3)
		var schema string
		if err := raw.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema); err != nil || schema != SpaceSchema(space) {
			_ = raw.Close()
			return nil, errors.New("workspace schema not ready")
		}
	}
	raw.SetConnMaxIdleTime(3 * time.Minute)
	raw.SetConnMaxLifetime(30 * time.Minute)
	if e = migrate(db.WithContext(ctx)); e != nil {
		_ = raw.Close()
		return nil, e
	}
	return db, nil
}
func migrate(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338102)").Error; e != nil {
			return e
		}
		if e := tx.Exec("CREATE TABLE IF NOT EXISTS schema_versions (name text PRIMARY KEY, digest text NOT NULL, installed_at timestamptz DEFAULT now())").Error; e != nil {
			return e
		}
		names, e := fs.Glob(migrations, "migrations/*.sql")
		if e != nil {
			return e
		}
		sort.Strings(names)
		var count int64
		if e = tx.Table("schema_versions").Count(&count).Error; e != nil {
			return e
		}
		if int(count) > len(names) {
			return errors.New("database schema is newer than server")
		}
		for _, name := range names {
			b, e := migrations.ReadFile(name)
			if e != nil {
				return e
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(b))
			var old string
			if e = tx.Raw("SELECT digest FROM schema_versions WHERE name=?", name).Scan(&old).Error; e != nil {
				return e
			}
			if old != "" {
				if old != hash {
					return fmt.Errorf("migration modified: %s", name)
				}
				continue
			}
			if e = tx.Exec(strings.TrimSpace(string(b))).Error; e != nil {
				return fmt.Errorf("migration %s: %w", name, e)
			}
			if e = tx.Exec("INSERT INTO schema_versions(name,digest) VALUES (?,?)", name, hash).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
func Audit(tx *gorm.DB, a core.Actor, action, target, outcome, rid string) error {
	ev := Event{ActorID: a.ID, ActorName: a.Name, Action: action, Target: target, Outcome: outcome, RequestID: rid}
	return tx.Create(&ev).Error
}
func Fresh(tx *gorm.DB, a core.Actor) error {
	var n int64
	if err := tx.Model(&User{}).Where("id=? AND revision=? AND active AND NOT must_change", a.ID, a.Revision).Count(&n).Error; err != nil {
		return err
	}
	if n != 1 {
		return core.Denied
	}
	return nil
}

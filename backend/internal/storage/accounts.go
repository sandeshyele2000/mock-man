package storage

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"gorm.io/gorm"
)

var ErrCredentials = errors.New("invalid email or password")
var ErrEmailTaken = errors.New("an account with this email already exists")

// Sessions deliberately have no expiry. Only the token hash is stored in PostgreSQL.
type Account struct {
	ID              string    `json:"id" gorm:"primaryKey"`
	Email           string    `json:"email" gorm:"uniqueIndex;not null"`
	PasswordHash    string    `json:"-"`
	PasswordSalt    string    `json:"-"`
	WorkspaceSchema string    `json:"-" gorm:"uniqueIndex;not null"`
	CreatedAt       time.Time `json:"-"`
}

func (Account) TableName() string { return "accounts" }

type accountSession struct {
	TokenHash string `gorm:"primaryKey"`
	AccountID string `gorm:"index;not null"`
	CreatedAt time.Time
}

func (accountSession) TableName() string { return "account_sessions" }

func (s *Store) InitAccounts(ctx context.Context) error {
	if err := s.DB.WithContext(ctx).Raw("SELECT current_schema()").Scan(&s.AccountSchema).Error; err != nil {
		return err
	}
	return s.DB.WithContext(ctx).AutoMigrate(&Account{}, &accountSession{})
}
func NormalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 || !strings.Contains(email, "@") {
		return "", errors.New("enter a valid email address")
	}
	return email, nil
}
func passwordKey(password, salt string) string {
	key, err := pbkdf2.Key(sha256.New, password, []byte(salt), 600000, 32)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(key)
}
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func (s *Store) Register(ctx context.Context, email, password, schema string) (Account, string, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return Account{}, "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if len(password) < 12 || len(password) > 1024 {
		return Account{}, "", fmt.Errorf("%w: password must be between 12 and 1024 bytes", ErrInvalid)
	}
	account := Account{ID: Revision(), Email: email, PasswordSalt: newToken()}
	account.PasswordHash = passwordKey(password, account.PasswordSalt)
	account.WorkspaceSchema = "mockman_ws_" + account.ID
	token := newToken()
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&account).Error; err != nil {
			var sqlError interface{ SQLState() string }
			if errors.As(err, &sqlError) && sqlError.SQLState() == "23505" {
				return ErrEmailTaken
			}
			return err
		}
		// Generated schema names contain only a fixed prefix and random hex digits.
		if err := tx.Exec("CREATE SCHEMA " + quoteIdentifier(account.WorkspaceSchema)).Error; err != nil {
			return err
		}
		if err := tx.Exec("SELECT set_config('search_path', ?, true)", quoteIdentifier(account.WorkspaceSchema)).Error; err != nil {
			return err
		}
		if err := tx.Exec(schema).Error; err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO workspace_state(id,version,schema_version) VALUES(true,1,2)").Error; err != nil {
			return err
		}
		return tx.Table(s.accountTable("account_sessions")).Create(&accountSession{TokenHash: tokenHash(token), AccountID: account.ID}).Error
	})
	return account, token, err
}
func (s *Store) Login(ctx context.Context, email, password string) (Account, string, error) {
	email, _ = NormalizeEmail(email)
	if len(password) > 1024 {
		return Account{}, "", ErrCredentials
	}
	var account Account
	err := s.DB.WithContext(ctx).Table(s.accountTable("accounts")).Where("email = ?", email).Take(&account).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return account, "", err
	}
	// Do the same expensive derivation for unknown accounts.
	salt := account.PasswordSalt
	if salt == "" {
		salt = strings.Repeat("0", 64)
	}
	actual := passwordKey(password, salt)
	if err != nil || subtle.ConstantTimeCompare([]byte(actual), []byte(account.PasswordHash)) != 1 {
		return Account{}, "", ErrCredentials
	}
	token := newToken()
	err = s.DB.WithContext(ctx).Table(s.accountTable("account_sessions")).Create(&accountSession{TokenHash: tokenHash(token), AccountID: account.ID}).Error
	return account, token, err
}
func (s *Store) SessionAccount(ctx context.Context, token string) (Account, error) {
	var account Account
	if len(token) != 64 {
		return account, ErrCredentials
	}
	err := s.DB.WithContext(ctx).Table(s.accountTable("accounts")+" AS a").Select("a.*").Joins("JOIN "+s.accountTable("account_sessions")+" AS sessions ON sessions.account_id = a.id").Where("sessions.token_hash = ?", tokenHash(token)).Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return account, ErrCredentials
	}
	return account, err
}
func (s *Store) Logout(ctx context.Context, token string) error {
	return s.DB.WithContext(ctx).Table(s.accountTable("account_sessions")).Where("token_hash = ?", tokenHash(token)).Delete(&accountSession{}).Error
}
func (s *Store) WorkspaceAccount(ctx context.Context, id string) (Account, error) {
	var account Account
	if len(id) != 32 {
		return account, ErrNotFound
	}
	err := s.DB.WithContext(ctx).Table(s.accountTable("accounts")).Where("id = ?", id).Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return account, ErrNotFound
	}
	return account, err
}
func quoteIdentifier(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
func (s *Store) accountTable(table string) string {
	return quoteIdentifier(s.AccountSchema) + "." + quoteIdentifier(table)
}

// A checked-out connection keeps search_path private to this request. Always
// restore it before returning the connection to the pool, including on panic.
func (s *Store) WithWorkspace(ctx context.Context, account Account, fn func(*Store) error) error {
	return s.DB.WithContext(ctx).Connection(func(db *gorm.DB) error {
		db = db.Session(&gorm.Session{NewDB: true})
		var previous string
		if err := db.Raw("SHOW search_path").Scan(&previous).Error; err != nil {
			return err
		}
		if err := db.Exec("SELECT set_config('search_path', ?, false)", quoteIdentifier(account.WorkspaceSchema)).Error; err != nil {
			return err
		}
		defer func() {
			resetContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if err := db.WithContext(resetContext).Exec("SELECT set_config('search_path', ?, false)", previous).Error; err != nil {
				// Never return a connection with the wrong workspace to the shared pool.
				if connection, ok := db.Statement.ConnPool.(*sql.Conn); ok {
					_ = connection.Raw(func(any) error { return driver.ErrBadConn })
				}
			}
		}()
		scoped := *s
		scoped.DB = db
		return fn(&scoped)
	})
}

func (s *Store) CleanupWorkspaces(ctx context.Context) error {
	if err := s.Cleanup(ctx); err != nil {
		return err
	}
	var accounts []Account
	if err := s.DB.WithContext(ctx).Table(s.accountTable("accounts")).Find(&accounts).Error; err != nil {
		return err
	}
	for _, account := range accounts {
		if account.WorkspaceSchema == s.AccountSchema {
			continue
		}
		if err := s.WithWorkspace(ctx, account, func(scoped *Store) error { return scoped.Cleanup(ctx) }); err != nil {
			return err
		}
	}
	return nil
}

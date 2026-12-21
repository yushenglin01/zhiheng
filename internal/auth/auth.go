package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

const Lifetime = 8 * time.Hour

func Digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func CSRF(key, id string) string {
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte("csrf:" + id))
	return hex.EncodeToString(h.Sum(nil))
}
func Hash(password string) (string, error) {
	if len(password) < 12 || len(password) > 72 || strings.TrimSpace(password) == "" {
		return "", core.Bad("密码需为 12 至 72 字节")
	}
	b, e := bcrypt.GenerateFromPassword([]byte(password), 12)
	return string(b), e
}
func Init(ctx context.Context, db *gorm.DB, c config.Config) (*rsa.PrivateKey, error) {
	var key *rsa.PrivateKey
	e := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(716338103)").Error; err != nil {
			return err
		}
		mode := "production"
		if c.Demo {
			mode = "demo"
		}
		var m store.Setting
		err := tx.First(&m, "key = ?", "mode").Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if e := tx.Create(&store.Setting{Key: "mode", Value: mode}).Error; e != nil {
				return e
			}
			hash, e := Hash(c.AdminPass)
			if e != nil {
				return e
			}
			admin := store.User{Actor: core.Actor{Login: "admin", Name: "平台管理员", Dept: "总部", Role: "admin", Active: true, Revision: 1, MustChange: !c.Demo}, Password: hash}
			if e = tx.Create(&admin).Error; e != nil {
				return e
			}
			if !c.Demo {
				if err := tx.Create(&store.Setting{Key: "setup.pending", Value: fmt.Sprint(admin.ID)}).Error; err != nil {
					return err
				}
			}
		} else if err != nil {
			return err
		} else if m.Value != mode {
			return errors.New("database belongs to another deployment mode")
		}
		// Persist a stable signing key so runtime authentication survives restarts.
		digest := sha256.Sum256([]byte("mate/jwks/" + c.Key))
		block, e := aes.NewCipher(digest[:])
		if e != nil {
			return e
		}
		box, e := cipher.NewGCM(block)
		if e != nil {
			return e
		}
		var record store.Setting
		err = tx.First(&record, "key = ?", "signing-key").Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			key, e = rsa.GenerateKey(rand.Reader, 3072)
			if e != nil {
				return e
			}
			nonce := make([]byte, box.NonceSize())
			if _, e = rand.Read(nonce); e != nil {
				return e
			}
			ciphertext := box.Seal(nonce, nonce, x509.MarshalPKCS1PrivateKey(key), []byte(mode))
			return tx.Create(&store.Setting{Key: "signing-key", Value: base64.StdEncoding.EncodeToString(ciphertext)}).Error
		}
		if err != nil {
			return err
		}
		ciphertext, e := base64.StdEncoding.DecodeString(record.Value)
		n := box.NonceSize()
		if e != nil || len(ciphertext) <= n {
			return errors.New("invalid signing key")
		}
		plain, e := box.Open(nil, ciphertext[:n], ciphertext[n:], []byte(mode))
		if e != nil {
			return errors.New("cannot unlock signing key, check ZH_SECRET")
		}
		key, e = x509.ParsePKCS1PrivateKey(plain)
		return e
	})
	return key, e
}

type bucket struct {
	N     int
	Until time.Time
}
type Limiter struct {
	sync.Mutex
	counts map[string]bucket
}

func (l *Limiter) Take(key string, max int, period time.Duration) bool {
	l.Lock()
	defer l.Unlock()
	now := time.Now()
	if l.counts == nil {
		l.counts = map[string]bucket{}
	}
	if len(l.counts) > 2048 {
		for k, v := range l.counts {
			if now.After(v.Until) {
				delete(l.counts, k)
			}
		}
	}
	b := l.counts[key]
	if now.After(b.Until) {
		b = bucket{Until: now.Add(period)}
	}
	if b.N >= max {
		return false
	}
	b.N++
	l.counts[key] = b
	return true
}
func openSession(tx *gorm.DB, actor core.Actor, oldSession string) (string, error) {
	if len(oldSession) == 64 {
		if e := tx.Delete(&store.Session{}, "id = ?", Digest(oldSession)).Error; e != nil {
			return "", e
		}
	}
	raw := config.Random(32)
	session := store.Session{Issuer: actor.Issuer, ID: Digest(raw), UserID: actor.ID, Revision: actor.Revision, ExpiresAt: time.Now().Add(Lifetime)}
	return raw, tx.Create(&session).Error
}
func Login(db *gorm.DB, username, password string, demo bool, rid, oldSession string) (core.Actor, string, error) {
	var u store.User
	var raw string
	rejected := false
	e := db.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("login=?", username).First(&u).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		now := time.Now()
		blocked := u.LockedUntil != nil && u.LockedUntil.After(now)
		allowed := err == nil && u.Active && u.SSOSubject == "" && !blocked
		if !demo {
			candidate := u.Password
			if candidate == "" || u.SSOSubject != "" {
				candidate = "$2a$12$P.aFgU.MgJ7/VCBWE9gS2eRLpFWlEOiUEyEU7ypG1Rw20L/6T7j5m"
			}
			allowed = bcrypt.CompareHashAndPassword([]byte(candidate), []byte(password)) == nil && allowed
		}
		if !allowed {
			rejected = true
			if u.ID > 0 && !blocked && !demo && u.SSOSubject == "" {
				in := map[string]any{"failures": u.Failures + 1}
				if u.Failures >= 5 {
					in["locked_until"] = now.Add(15 * time.Minute)
					in["failures"] = 0
				}
				if e := tx.Model(&u).Updates(in).Error; e != nil {
					return e
				}
			}
			return store.Audit(tx, u.Actor, "login", "会话", "denied", rid)
		}
		if e := tx.Model(&u).Updates(map[string]any{"failures": 0, "locked_until": nil}).Error; e != nil {
			return e
		}
		raw, err = openSession(tx, u.Actor, oldSession)
		if err != nil {
			return err
		}
		return store.Audit(tx, u.Actor, "login", "会话", "success", rid)
	})
	if rejected && e == nil {
		e = core.Fail(401, "登录失败，请检查账号和密码。连续失败 6 次将锁定 15 分钟")
	}
	return u.Actor, raw, e
}
func Current(db *gorm.DB, raw string) (core.Actor, error) {
	var u store.User
	if len(raw) != 64 {
		return u.Actor, core.Fail(401, "请登录")
	}
	var row struct {
		store.User
		SessionIssuer string
	}
	e := db.Model(&store.User{}).Select("users.*, s.issuer AS session_issuer").Joins("JOIN sessions s ON s.user_id = users.id AND s.revision=users.revision").Where("s.id = ? AND s.expires_at>now() AND users.active AND (s.issuer='' OR EXISTS(SELECT 1 FROM oidc_identities f WHERE f.user_id=users.id AND f.issuer=s.issuer))", Digest(raw)).Take(&row).Error
	u = row.User
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return core.Actor{}, core.Fail(401, "会话已失效，请重新登录")
	}
	u.SSO = row.SessionIssuer != ""
	u.Issuer = row.SessionIssuer
	return u.Actor, e
}
func Change(db *gorm.DB, a core.Actor, old, next, rid string) error {
	if a.SSO {
		return core.Denied
	}
	if old == next {
		return core.Bad("新密码不能与旧密码相同")
	}
	hash, err := Hash(next)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var u store.User
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, a.ID).Error; e != nil {
			return e
		}
		if u.Revision != a.Revision || bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(old)) != nil {
			return core.Bad("当前密码不正确或会话已更新")
		}
		if e := tx.Model(&u).Updates(map[string]any{"password": hash, "revision": u.Revision + 1, "must_change": false}).Error; e != nil {
			return e
		}
		if e := tx.Where("user_id=?", u.ID).Delete(&store.Session{}).Error; e != nil {
			return e
		}
		if a.Login == "admin" && a.MustChange {
			if e := tx.Where("key='setup.pending' AND value=?", fmt.Sprint(a.ID)).Delete(&store.Setting{}).Error; e != nil {
				return e
			}
		}
		return store.Audit(tx, a, "password", fmt.Sprint(a.ID), "success", rid)
	})
}

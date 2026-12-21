package store

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"regexp"
)

// Each tenant pool is capped at 7 connections. Eight slots plus the control
// pool and admin/backup headroom fit the bundled PostgreSQL configuration.
const SpaceSlots = 8

func SpaceSchema(id int64) string {
	if id < 1 || id > SpaceSlots {
		return ""
	}
	return fmt.Sprintf("zh_space_%d", id)
}

const spaceSlotCheck = `SELECT count(*) FROM pg_catalog.pg_namespace n WHERE nspname=?
 AND pg_catalog.pg_get_userbyid(nspowner)=current_user AND pg_catalog.obj_description(n.oid,'pg_namespace')='zhiheng workspace slot'`

func PreparedSpace(db *gorm.DB, id int64) bool {
	var n int64
	return SpaceSchema(id) != "" && db.Raw(spaceSlotCheck, SpaceSchema(id)).Scan(&n).Error == nil && n == 1
}
func UseSpace(tx *gorm.DB, id int64) error {
	if !PreparedSpace(tx, id) {
		return errors.New("workspace database is not provisioned")
	}
	return tx.Exec("SET LOCAL search_path = " + SpaceSchema(id)).Error
}
func UseDefault(tx *gorm.DB) error { return tx.Exec("SET LOCAL search_path = public").Error }

var validSequence = regexp.MustCompile("^[a-z][a-z0-9_]*$")

func InitSpace(tx *gorm.DB, id int64) error {
	if e := UseSpace(tx, id); e != nil {
		return e
	}
	var n int64
	if e := tx.Raw(`SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace`).Scan(&n).Error; e != nil {
		return e
	}
	if n != 0 {
		return errors.New("refusing to reuse an occupied workspace schema")
	}
	if e := migrate(tx); e != nil {
		return e
	}
	var seq []string
	if e := tx.Raw("SELECT sequencename FROM pg_sequences WHERE schemaname=current_schema()").Scan(&seq).Error; e != nil {
		return e
	}
	// Local built-ins retain their migration IDs. Allocate new objects in
	// disjoint ranges to prevent confusion when a user pastes a foreign ID.
	for _, name := range seq {
		if !validSequence.MatchString(name) {
			return errors.New("invalid sequence name")
		}
		if e := tx.Exec(fmt.Sprintf("ALTER SEQUENCE %s RESTART WITH %d", name, id*1000000000+1)).Error; e != nil {
			return e
		}
	}
	return nil
}

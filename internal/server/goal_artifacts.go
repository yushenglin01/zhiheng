package server

import (
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/core"
	"zhiheng/internal/goals"
	"zhiheng/internal/store"
)

// Immutable, board-local versions. The source run is never overwritten or
// represented as having generated an owner's correction.
type goalArtifact struct {
	ID        int64     `json:"id"`
	BoardID   int64     `json:"boardId"`
	Step      int       `json:"step"`
	Slot      string    `json:"slot"`
	Version   int       `json:"version"`
	RunID     int64     `json:"runId"`
	Body      string    `json:"body"`
	Digest    string    `json:"-"`
	Origin    string    `json:"origin"`
	AuthorID  int64     `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
}

func (goalArtifact) TableName() string { return "ai_goal_artifacts" }

// Caller holds the board row lock (also held by the scheduler).
func (b board) publishVersion(tx *gorm.DB, step int, runID int64, slot, origin, body string) (goalArtifact, error) {
	v := goalArtifact{BoardID: b.ID, Step: step, RunID: runID, Slot: slot, Body: body, AuthorID: b.OwnerID, Origin: origin, Digest: tokenHash(body)}
	if !goals.ArtifactObject([]byte(body)) {
		return v, core.Bad("请提交不超过 32,000 字节、顶层键唯一的 JSON 对象")
	}
	var n int
	if err := tx.Model(&goalArtifact{}).Select("COALESCE(MAX(version),0)").Where("board_id=? AND slot=?", b.ID, slot).Scan(&n).Error; err != nil {
		return v, err
	}
	if n >= 40 && origin == "owner" {
		return v, core.Bad("该槽位已达 40 版，请另建目标")
	}
	v.Version = n + 1
	err := tx.Create(&v).Error
	return v, err
}
func (a *App) goalArtifactStep(r *request, step int) (board, error) {
	var b board
	if err := ownBoards(r.DB, r.Actor, "goal").First(&b, r.ID()).Error; err != nil {
		return b, err
	}
	if !b.allows(r.Actor) || b.Policy == nil || step < 1 || step > len(b.Steps) || b.Policy.Checks[step-1].Slot == "" {
		return b, core.Denied
	}
	return b, nil
}
func (a *App) checkArtifactSource(r *request, b board, step int, runID int64) error {
	if runID <= 0 {
		return core.Conflict
	}
	d, _, err := a.boardAnswer(r.Ctx(), r.DB, r.Actor, b.ID, runID)
	if err != nil {
		return err
	}
	if d.Delegation != b.code() || d.AgentID != b.Steps[step-1].Task.AgentID {
		return core.Denied
	}
	if len(d.ContextIDs) > 0 {
		_, err = a.discussionContext(r.Ctx(), r.DB, r.Actor, d)
	}
	return err
}
func (a *App) goalArtifacts(r *request) (any, error) {
	step, _ := strconv.Atoi(r.Query("step"))
	b, err := a.goalArtifactStep(r, step)
	if err != nil {
		return nil, err
	}
	slot := b.Policy.Checks[step-1].Slot
	rows := []goalArtifact{}
	if err := r.DB.Where("board_id=? AND step=? AND slot=?", b.ID, step, slot).Order("version DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	checked := map[int64]bool{}
	for _, v := range rows {
		if tokenHash(v.Body) != v.Digest {
			return nil, core.Conflict
		}
		if checked[v.RunID] {
			continue
		}
		if err := a.checkArtifactSource(r, b, step, v.RunID); err != nil {
			return nil, err
		}
		checked[v.RunID] = true
	}
	var selected *int64
	if id := b.Steps[step-1].JobID; id > 0 {
		var attempt goalAttempt
		if err := r.DB.Where("board_id=? AND step=? AND run_id=?", b.ID, step, id).First(&attempt).Error; err != nil {
			return nil, err
		}
		if attempt.Slot == slot {
			selected = attempt.ArtifactID
		}
	}
	if err := r.Audit(r.DB, "ai.goal.artifacts.read", fmt.Sprintf("#%d · %d", b.ID, step)); err != nil {
		return nil, err
	}
	return obj{"items": rows, "selected": selected, "revision": b.Revision}, store.Fresh(r.DB, r.Actor)
}
func (a *App) editGoalArtifact(r *request) (any, error) {
	var p struct {
		Revision int64  `json:"revision"`
		Step     int    `json:"step"`
		Action   string `json:"action"`
		Body     string `json:"body"`
		Version  int    `json:"version"`
	}
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	old, err := a.goalArtifactStep(r, p.Step)
	if err != nil {
		return nil, err
	}
	check := old.Policy.Checks[p.Step-1]
	s := old.Steps[p.Step-1]
	if old.Revision != p.Revision || s.State != "inspect" && s.State != "blocked" || s.JobID == 0 {
		return nil, core.Conflict
	}
	if err := a.checkArtifactSource(r, old, p.Step, s.JobID); err != nil {
		return nil, err
	}
	var v goalArtifact
	switch p.Action {
	case "publish":
		if p.Version != 0 || !goals.ArtifactObject([]byte(p.Body)) {
			return nil, core.Bad("请提交顶层键唯一的 JSON 对象，最多 32,000 字节")
		}
	case "bind":
		if p.Version < 1 || p.Body != "" {
			return nil, core.Bad("请选择已发布的版本")
		}
		if err := r.DB.Where("board_id=? AND step=? AND slot=? AND version=?", old.ID, p.Step, check.Slot, p.Version).First(&v).Error; err != nil {
			return nil, err
		}
		if tokenHash(v.Body) != v.Digest {
			return nil, core.Conflict
		}
		if v.RunID != s.JobID {
			if err := a.checkArtifactSource(r, old, p.Step, v.RunID); err != nil {
				return nil, err
			}
		}
	default:
		return nil, core.Bad("未知产物操作")
	}
	var b board
	err = r.manage(func(tx *gorm.DB) error {
		if e := ownBoards(tx, r.Actor, "goal").Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, old.ID).Error; e != nil {
			return e
		}
		if !b.allows(r.Actor) || b.Revision != p.Revision || b.NextAt == nil || time.Now().After(b.ExpiresAt) {
			return core.Conflict
		}
		var attempt goalAttempt
		if e := tx.Where("board_id=? AND step=? AND run_id=? AND state=?", b.ID, p.Step, s.JobID, s.State).First(&attempt).Error; e != nil {
			return e
		}
		if p.Action == "publish" {
			var e error
			v, e = b.publishVersion(tx, p.Step, s.JobID, check.Slot, "owner", p.Body)
			if e != nil {
				return e
			}
		} else {
			valid, detail := check.Assess("", []byte(v.Body))
			// Even a passing manual correction always requires independent consent.
			s.State = "blocked"
			s.Issue = detail
			if valid {
				s.State = "inspect"
				s.Issue = ""
			}
			attempt.Slot = check.Slot
			attempt.CheckRevision = check.Revision
			attempt.ArtifactID = &v.ID
			attempt.Digest = v.Digest
			attempt.State = s.State
			attempt.Detail = detail
			if err := tx.Save(&attempt).Error; err != nil {
				return err
			}
			b.Steps[p.Step-1] = s
			now := time.Now()
			b.NextAt = &now
			if b.State != "paused" {
				b.State = s.State
			}
		}
		b.record(p.Step, r.Actor.Name, p.Action, fmt.Sprintf("%s · v%d", v.Slot, v.Version))
		b.Revision++
		if err := tx.Save(&b).Error; err != nil {
			return err
		}
		return r.Audit(tx, "ai.goal.artifacts."+p.Action, fmt.Sprintf("#%d · %d · v%d", b.ID, p.Step, v.Version))
	})
	return obj{"board": b, "version": v.Version}, err
}

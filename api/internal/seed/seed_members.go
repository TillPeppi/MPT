package seed

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"mpt/api/internal/store"
)

// seedCustomerNoteKey: wie memberCustomerNoteKey in internal/httpapi/member_data.go. Das Check-up hat nur eine
// Spalte `note` (intern); die Notiz für den Kunden liegt unter diesem Schlüssel in `screen`.
const seedCustomerNoteKey = "_customerNote"

type seedSet struct {
	Reps *float64 `json:"reps"`
	Kg   *float64 `json:"kg"`
	Sec  *float64 `json:"sec"`
	M    *float64 `json:"m"`
	Kcal *float64 `json:"kcal"`
}

type seedLog struct {
	ID    string               `json:"id"`
	DayID string               `json:"dayId"`
	Date  string               `json:"date"`
	Note  string               `json:"note"`
	Sets  map[string][]seedSet `json:"sets"`
}

type seedPlan struct {
	ID     string          `json:"id"`
	Title  string          `json:"title"`
	Status string          `json:"status"`
	Start  string          `json:"start"`
	End    *string         `json:"end"`
	Goal   string          `json:"goal"`
	Note   string          `json:"note"`
	Days   json.RawMessage `json:"days"`
	Logs   []seedLog       `json:"logs"`
}

type seedMeasurement struct {
	ID        string          `json:"id"`
	Date      string          `json:"date"`
	Weight    *float64        `json:"weight"`
	LeanMass  *float64        `json:"leanMass"`
	Bodyfat   *float64        `json:"bodyfat"`
	Skinfolds json.RawMessage `json:"skinfolds"`
	Girths    json.RawMessage `json:"girths"`
	Note      string          `json:"note"`
}

type seedCheckup struct {
	ID            string          `json:"id"`
	Date          string          `json:"date"`
	MeasurementID *string         `json:"measurementId"`
	PlanID        *string         `json:"planId"`
	Screen        json.RawMessage `json:"screen"`
	Note          string          `json:"note"`
	CustomerNote  string          `json:"customerNote"`
	CreatedAt     string          `json:"createdAt"`
}

type seedMember struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	Email              string    `json:"email"`
	Phone              string    `json:"phone"`
	CreatedAt          string    `json:"createdAt"`
	Active             bool      `json:"active"`
	Notes              string    `json:"notes"`
	Tariff             string    `json:"tariff"`
	Groups             []string  `json:"groups"`
	Birthday           *string   `json:"birthday"`
	Goal               string    `json:"goal"`
	TrialStart         *string   `json:"trialStart"`
	TrialEnd           *string   `json:"trialEnd"`
	NextMeasurementDue *string   `json:"nextMeasurementDue"`
	Pw                 *legacyPw `json:"pw"`
	Invite             *struct {
		Hash string `json:"hash"`
		Exp  int64  `json:"exp"` // ms seit Epoch
	} `json:"invite"`
	Plans        []seedPlan        `json:"plans"`
	Measurements []seedMeasurement `json:"measurements"`
	Checkups     []seedCheckup     `json:"checkups"`
}

// seedMembers: members.json → members, plans, training_logs, log_sets, measurements, checkups;
// recaps.json → recaps; orders.json → orders, order_items (inkl. Sequenz für die nächste Nummer).
// Passwörter im Mock-Format {algo:"scrypt",salt,hash} werden übernommen (beim ersten Login auf argon2id umgestellt);
// offene Einladungen behalten ihren Hash und Ablauf. Datumsangaben, die in der Mock-API verschoben werden
// (nächste Messung, Recap-Wochen), werden um dieselben ganzen Wochen verschoben.
func seedMembers(ctx context.Context, tx pgx.Tx, _ *store.Queries, opt Options) error {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		loc = time.UTC
	}
	today := time.Now().In(loc)

	var mf struct {
		Base    string       `json:"base"`
		Members []seedMember `json:"members"`
	}
	if err := readJSON(opt.Dir, "members.json", &mf); err != nil {
		return err
	}
	shift, err := seedWeekShift(mf.Base, today)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, m := range mf.Members {
		if err := seedMember1(ctx, tx, m, shift, loc); err != nil {
			return fmt.Errorf("kunde %s: %w", m.ID, err)
		}
		known[m.ID] = true
	}

	var rf struct {
		Base   string      `json:"base"`
		Recaps []seedRecap `json:"recaps"`
	}
	if err := readJSON(opt.Dir, "recaps.json", &rf); err != nil {
		return err
	}
	rshift, err := seedWeekShift(rf.Base, today)
	if err != nil {
		return err
	}
	for _, r := range rf.Recaps {
		if !known[r.MemberID] {
			continue
		}
		if err := seedRecap1(ctx, tx, r, rshift, loc); err != nil {
			return fmt.Errorf("recap %s: %w", r.ID, err)
		}
	}
	return seedOrders(ctx, tx, opt, known, loc)
}

func seedOptDate(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

func seedMember1(ctx context.Context, tx pgx.Tx, m seedMember, shift int, loc *time.Location) error {
	pw, err := m.Pw.stored()
	if err != nil {
		return err
	}
	created, err := seedTimestamp(m.CreatedAt, loc)
	if err != nil {
		return err
	}
	var next *string
	if d := seedOptDate(m.NextMeasurementDue); d != nil {
		s, err := seedShiftDate(*d, shift)
		if err != nil {
			return err
		}
		next = &s
	}
	var inviteHash *string
	var inviteExp *time.Time
	if m.Invite != nil && m.Invite.Hash != "" {
		inviteHash = &m.Invite.Hash
		t := time.UnixMilli(m.Invite.Exp)
		inviteExp = &t
	}
	groups := m.Groups
	if groups == nil {
		groups = []string{}
	}
	tariff := m.Tariff
	if _, err := tx.Exec(ctx, `INSERT INTO members (id, email, name, phone, birthday, goal, active, tariff, groups, trial_start,
			trial_end, next_measurement_due, notes, password_hash, invite_hash, invite_expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5::date, $6, $7, $8, $9, $10::date, $11::date, $12::date, $13, $14, $15, $16, $17)`,
		m.ID, m.Email, m.Name, m.Phone, seedOptDate(m.Birthday), m.Goal, m.Active, tariff, groups,
		seedOptDate(m.TrialStart), seedOptDate(m.TrialEnd), next, m.Notes, pw, inviteHash, inviteExp, created); err != nil {
		return err
	}

	planIDs := map[string]bool{}
	for i, p := range m.Plans {
		// created_at steigt je Plan leicht an, damit die Reihenfolge der Datei erhalten bleibt
		at := created.Add(time.Duration(i) * time.Millisecond)
		days := p.Days
		if len(days) == 0 {
			days = json.RawMessage(`[]`)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plans (id, member_id, title, status, start_date, end_date, goal, note, days, created_at)
			VALUES ($1, $2, $3, $4, $5::date, $6::date, $7, $8, $9, $10)`,
			p.ID, m.ID, p.Title, p.Status, p.Start, seedOptDate(p.End), p.Goal, p.Note, []byte(days), at); err != nil {
			return fmt.Errorf("plan %s: %w", p.ID, err)
		}
		planIDs[p.ID] = true
		for _, l := range p.Logs {
			if err := seedLog1(ctx, tx, p.ID, l); err != nil {
				return fmt.Errorf("log %s: %w", l.ID, err)
			}
		}
	}

	msIDs := map[string]bool{}
	for i, ms := range m.Measurements {
		skin, girth := ms.Skinfolds, ms.Girths
		if len(skin) == 0 {
			skin = json.RawMessage(`{}`)
		}
		if len(girth) == 0 {
			girth = json.RawMessage(`{}`)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO measurements (id, member_id, date, weight, lean_mass, bodyfat, skinfolds, girths, note, created_at)
			VALUES ($1, $2, $3::date, $4, $5, $6, $7, $8, $9, $10)`,
			ms.ID, m.ID, ms.Date, ms.Weight, ms.LeanMass, ms.Bodyfat, []byte(skin), []byte(girth), ms.Note,
			created.Add(time.Duration(i)*time.Millisecond)); err != nil {
			return fmt.Errorf("messung %s: %w", ms.ID, err)
		}
		msIDs[ms.ID] = true
	}

	for _, c := range m.Checkups {
		screen := map[string]any{}
		if len(c.Screen) > 0 {
			if err := json.Unmarshal(c.Screen, &screen); err != nil {
				return fmt.Errorf("check-up %s: %w", c.ID, err)
			}
		}
		if c.CustomerNote != "" {
			screen[seedCustomerNoteKey] = map[string]any{"flag": false, "note": c.CustomerNote}
		}
		sb, err := json.Marshal(screen)
		if err != nil {
			return err
		}
		var msID, plID *string
		if c.MeasurementID != nil && msIDs[*c.MeasurementID] {
			msID = c.MeasurementID
		}
		if c.PlanID != nil && planIDs[*c.PlanID] {
			plID = c.PlanID
		}
		at := created
		if c.CreatedAt != "" {
			if at, err = seedTimestamp(c.CreatedAt, loc); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO checkups (id, member_id, date, measurement_id, plan_id, screen, note, created_at)
			VALUES ($1, $2, $3::date, $4, $5, $6, $7, $8)`,
			c.ID, m.ID, c.Date, msID, plID, sb, c.Note, at); err != nil {
			return fmt.Errorf("check-up %s: %w", c.ID, err)
		}
	}
	return nil
}

func seedLog1(ctx context.Context, tx pgx.Tx, planID string, l seedLog) error {
	if _, err := tx.Exec(ctx, `INSERT INTO training_logs (id, plan_id, day_id, date, note) VALUES ($1, $2, $3, $4::date, $5)`,
		l.ID, planID, l.DayID, l.Date, l.Note); err != nil {
		return err
	}
	b := &pgx.Batch{}
	for ex, sets := range l.Sets {
		for i, s := range sets {
			b.Queue(`INSERT INTO log_sets (log_id, exercise_id, set_no, reps, kg, sec, m, kcal) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				l.ID, ex, i+1, s.Reps, s.Kg, s.Sec, s.M, s.Kcal)
		}
	}
	if b.Len() == 0 {
		return nil
	}
	br := tx.SendBatch(ctx, b)
	defer br.Close()
	for i := 0; i < b.Len(); i++ {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return br.Close()
}

type seedRecap struct {
	ID         string          `json:"id"`
	MemberID   string          `json:"memberId"`
	WeekStart  string          `json:"weekStart"`
	Answers    json.RawMessage `json:"answers"`
	Sessions   int             `json:"sessions"`
	Components json.RawMessage `json:"components"`
	Score      float64         `json:"score"`
	CreatedAt  string          `json:"createdAt"`
}

func seedRecap1(ctx context.Context, tx pgx.Tx, r seedRecap, shift int, loc *time.Location) error {
	ws, err := seedShiftDate(r.WeekStart, shift)
	if err != nil {
		return err
	}
	d, _ := time.Parse(time.DateOnly, ws)
	y, w := d.ISOWeek() // wie die Mock-API: Woche aus dem verschobenen Montag neu berechnet
	created, err := seedTimestamp(r.CreatedAt, loc)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO recaps (id, member_id, week, week_start, answers, sessions, components, score, created_at)
		VALUES ($1, $2, $3, $4::date, $5, $6, $7, $8, $9)`,
		r.ID, r.MemberID, fmt.Sprintf("%d-W%02d", y, w), ws, []byte(r.Answers), r.Sessions, []byte(r.Components), r.Score, created)
	return err
}

func seedOrders(ctx context.Context, tx pgx.Tx, opt Options, known map[string]bool, loc *time.Location) error {
	var f struct {
		Seq    int `json:"seq"`
		Orders []struct {
			ID        string  `json:"id"`
			No        string  `json:"no"`
			MemberID  *string `json:"memberId"`
			CreatedAt string  `json:"createdAt"`
			UpdatedAt string  `json:"updatedAt"`
			Status    string  `json:"status"`
			Customer  struct {
				Name  string `json:"name"`
				Email string `json:"email"`
				Phone string `json:"phone"`
				Note  string `json:"note"`
			} `json:"customer"`
			Items []struct {
				ProductID string  `json:"productId"`
				Name      string  `json:"name"`
				Variant   string  `json:"variant"`
				Qty       int     `json:"qty"`
				Price     float64 `json:"price"`
				Sum       float64 `json:"sum"`
			} `json:"items"`
			Total        float64 `json:"total"`
			InternalNote string  `json:"internalNote"`
		} `json:"orders"`
	}
	if err := readJSON(opt.Dir, "orders.json", &f); err != nil {
		return err
	}
	for _, o := range f.Orders {
		created, err := seedTimestamp(o.CreatedAt, loc)
		if err != nil {
			return err
		}
		updated := created
		if o.UpdatedAt != "" {
			if updated, err = seedTimestamp(o.UpdatedAt, loc); err != nil {
				return err
			}
		}
		var member *string
		if o.MemberID != nil && known[*o.MemberID] {
			member = o.MemberID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO orders (id, no, member_id, status, customer_name, customer_email, customer_phone,
				customer_note, total, internal_note, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			o.ID, o.No, member, o.Status, o.Customer.Name, o.Customer.Email, o.Customer.Phone, o.Customer.Note,
			o.Total, o.InternalNote, created, updated); err != nil {
			return fmt.Errorf("anfrage %s: %w", o.ID, err)
		}
		for i, it := range o.Items {
			if _, err := tx.Exec(ctx, `INSERT INTO order_items (order_id, pos, product_id, name, variant, qty, price, sum)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				o.ID, i+1, it.ProductID, it.Name, it.Variant, it.Qty, it.Price, it.Sum); err != nil {
				return fmt.Errorf("anfrage %s: %w", o.ID, err)
			}
		}
	}
	// Die nächste Nummer folgt auf die höchste vergebene (Mock: seq = zuletzt vergebene Nummer).
	if f.Seq > 0 {
		if _, err := tx.Exec(ctx, `SELECT setval('order_no_seq', GREATEST($1::bigint, 1000))`, f.Seq); err != nil {
			return err
		}
	}
	return nil
}

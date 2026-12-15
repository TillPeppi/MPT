package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"mpt/api/internal/auth"
	"mpt/api/internal/store"
)

// ---------------------------------------------------------------- Rechte
//
// Rollen (Konzept 04.12.2026, Abschnitt „Rollen & Rechte“):
//   owner   = Chef: alles.
//   trainer = Trainer/Mitarbeiter: Dashboard, Kunden-Akten inkl. Training/Check-up/Messungen,
//             Buchungen, Termine, Anwesenheit. Zusatzrechte nur nach Freigabe (perm*).
// Nur der Chef: Konten, DSGVO-Export und Kunden löschen.
// Kunden: nur eigene Daten, immer über die Sitzung (nie über eine ID aus dem Request).

type perm string

const (
	permStaff   perm = ""        // jedes aktive Admin-Konto (Chef oder Trainer)
	permContent perm = "content" // Website-Inhalte, Einstellungen, Bilder
	permNews    perm = "news"    // News anlegen/ändern/senden
	permShop    perm = "shop"    // Shop-Anfragen, Produkte
	permOwner   perm = "owner"   // nur Chef
)

const (
	roleOwner   = "owner"
	roleTrainer = "trainer"
)

var allPerms = []string{string(permContent), string(permNews), string(permShop)}

func hasPerm(a store.Admin, p perm) bool {
	switch {
	case a.Role == roleOwner:
		return true
	case p == permStaff:
		return true
	case p == permOwner:
		return false
	default:
		return slices.Contains(a.Permissions, string(p))
	}
}

// effectivePerms: beim Chef alle, sonst die freigegebenen.
func effectivePerms(a store.Admin) []string {
	if a.Role == roleOwner {
		return slices.Clone(allPerms)
	}
	out := []string{}
	for _, p := range allPerms {
		if slices.Contains(a.Permissions, p) {
			out = append(out, p)
		}
	}
	return out
}

var (
	errLoginRequired = Fail(http.StatusUnauthorized, "Bitte melde dich an.")
	errForbidden     = Fail(http.StatusForbidden, "Dafür fehlt dir die Berechtigung.")
	errMustChangePw  = Fail(http.StatusForbidden, "Bitte ändere zuerst dein Startpasswort.")
)

// adminSession lädt die Admin-Sitzung aus dem Cookie (nil, nil = nicht angemeldet).
func (s *Server) adminSession(ctx context.Context) (*store.Admin, error) {
	tok := infoFrom(ctx).adminToken
	if tok == "" || !auth.PlausibleToken(tok) {
		return nil, nil
	}
	row, err := s.q.GetAdminSession(ctx, auth.HashToken(tok))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.Admin, nil
}

// requireAdmin: angemeldetes, aktives Admin-Konto mit Recht p. Solange das Startpasswort nicht geändert ist,
// sind nur Sitzung, Logout und Passwortwechsel erlaubt (dafür requireAdminAllowInitial).
func (s *Server) requireAdmin(ctx context.Context, p perm) (store.Admin, error) {
	a, err := s.requireAdminAllowInitial(ctx)
	if err != nil {
		return store.Admin{}, err
	}
	if a.MustChangePassword {
		return store.Admin{}, errMustChangePw
	}
	if !hasPerm(a, p) {
		return store.Admin{}, errForbidden
	}
	return a, nil
}

func (s *Server) requireAdminAllowInitial(ctx context.Context) (store.Admin, error) {
	a, err := s.adminSession(ctx)
	if err != nil {
		return store.Admin{}, err
	}
	if a == nil {
		return store.Admin{}, errLoginRequired
	}
	return *a, nil
}

// memberSession lädt die Kunden-Sitzung aus dem Cookie (nil, nil = nicht angemeldet).
func (s *Server) memberSession(ctx context.Context) (*store.Member, error) {
	tok := infoFrom(ctx).memberToken
	if tok == "" || !auth.PlausibleToken(tok) {
		return nil, nil
	}
	row, err := s.q.GetMemberSession(ctx, auth.HashToken(tok))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.Member, nil
}

// requireMember: angemeldeter, aktiver Kunde. Alle Kunden-Endpunkte arbeiten nur mit m.ID.
func (s *Server) requireMember(ctx context.Context) (store.Member, error) {
	m, err := s.memberSession(ctx)
	if err != nil {
		return store.Member{}, err
	}
	if m == nil {
		return store.Member{}, errLoginRequired
	}
	return *m, nil
}

// ---------------------------------------------------------------- Änderungsprotokoll

type actor struct {
	typ, id, name string
}

func adminActor(a store.Admin) actor { return actor{"admin", a.ID, a.Name} }

// Kunden: nur die ID ins Protokoll (kein Name, DSGVO-Datensparsamkeit).
func memberActor(m store.Member) actor { return actor{"member", m.ID, ""} }

var systemActor = actor{typ: "system"}

// audit schreibt einen Eintrag ins Änderungsprotokoll (in derselben Transaktion wie die Änderung).
// details: nur Metadaten (geänderte Feldnamen, Status), niemals Gesundheitswerte oder Passwörter.
func (s *Server) audit(ctx context.Context, q *store.Queries, who actor, action, entity, entityID string, details map[string]any) error {
	if details == nil {
		details = map[string]any{}
	}
	b, err := json.Marshal(details)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, store.InsertAuditParams{
		ActorType: who.typ, ActorID: who.id, ActorName: who.name,
		Action: action, Entity: entity, EntityID: entityID,
		Ip: clientIP(ctx), Details: b,
	})
}

// notify legt eine Benachrichtigung in die Outbox (Versand per Mail/Push folgt in Schritt 12).
func (s *Server) notify(ctx context.Context, q *store.Queries, memberID, kind string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return q.InsertNotification(ctx, store.InsertNotificationParams{MemberID: memberID, Kind: kind, Payload: b})
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"mpt/api/internal/apigen"
	"mpt/api/internal/auth"
	"mpt/api/internal/store"
)

var (
	errTooManyAttempts = Fail(http.StatusTooManyRequests, "Zu viele Fehlversuche. Bitte warte ein paar Minuten und versuche es dann erneut.")
	errInviteInvalid   = Fail(http.StatusBadRequest, "Einladung ungültig oder abgelaufen.")
)

// netKey: IP-Netz für Konto-Limits (/24 bzw. /64), damit ein Angreifer aus einem anderen Netz
// ein Konto nicht für alle aussperren kann.
func netKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	bits := 64
	if a.Is4() {
		bits = 24
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return ip
	}
	return p.String()
}

// loginGate reserviert atomar einen Versuch in allen Login-Limits (IP, Konto+Netz, Konto gesamt).
// ok=false → 429. done(true) nach Erfolg gibt die Reservierungen frei, done(false) lässt sie als Fehlversuch stehen.
func (s *Server) loginGate(ctx context.Context, kind, account string) (done func(success bool), ok bool) {
	ip := clientIP(ctx)
	ipKey := kind + ":" + ip
	netK := kind + ":" + account + "|" + netKey(ip)
	acctK := kind + ":" + account
	if !s.loginIPLimit.Allow(ipKey) {
		return nil, false
	}
	if !s.loginUserLimit.Allow(netK) {
		s.loginIPLimit.Undo(ipKey)
		return nil, false
	}
	if !s.loginAcctLimit.Allow(acctK) {
		s.loginIPLimit.Undo(ipKey)
		s.loginUserLimit.Undo(netK)
		return nil, false
	}
	return func(success bool) {
		if success {
			s.loginIPLimit.Undo(ipKey)
			s.loginUserLimit.Reset(netK)
			s.loginAcctLimit.Undo(acctK)
		}
	}, true
}

func ok() apigen.OkResult { return apigen.OkResult{Ok: true} }

// policyErr wandelt eine Passwort-Regelverletzung in einen 400er.
func policyErr(err error) error {
	var pe *auth.PolicyError
	if errors.As(err, &pe) {
		return Fail(http.StatusBadRequest, pe.Message)
	}
	return err
}

func firstName(name string) string {
	if f := strings.Fields(name); len(f) > 0 {
		return f[0]
	}
	return name
}

// startMemberSession legt eine Sitzung an und setzt das Cookie mpt_member.
func (s *Server) startMemberSession(ctx context.Context, q *store.Queries, memberID string) error {
	tok, hash, err := auth.NewToken()
	if err != nil {
		return err
	}
	if err := q.CreateMemberSession(ctx, store.CreateMemberSessionParams{
		TokenHash: hash, MemberID: memberID, ExpiresAt: pgTS(time.Now().Add(s.cfg.MemberSessionTTL)), // echte Zeit: die DB prüft gegen now()
	}); err != nil {
		return err
	}
	infoFrom(ctx).addCookie(s.sessionCookie(memberCookie, tok, int(s.cfg.MemberSessionTTL.Seconds())))
	return nil
}

// MemberLogin: POST /api/member/login
func (h *handlers) MemberLogin(ctx context.Context, req apigen.MemberLoginRequestObject) (apigen.MemberLoginResponseObject, error) {
	s := h.s
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	email := strings.ToLower(cleanText(req.Body.Email, 200))
	done, allowed := s.loginGate(ctx, "member", email)
	if !allowed {
		return nil, errTooManyAttempts
	}
	m, err := s.q.GetMemberByEmail(ctx, email)
	var stored *string
	switch {
	case err == nil:
		stored = m.PasswordHash
	case !isNoRows(err):
		return nil, err
	}
	okPw, rehash := auth.VerifyPassword(req.Body.Pass, stored)
	if err != nil || !okPw || !m.Active {
		done(false)
		return nil, Fail(http.StatusUnauthorized, "E-Mail oder Passwort stimmt nicht.")
	}
	done(true)

	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if rehash {
			// Alter Hash (scrypt aus der Mock-API) → argon2id
			if nh, err := auth.HashPassword(req.Body.Pass); err == nil {
				if err := q.SetMemberPassword(ctx, store.SetMemberPasswordParams{ID: m.ID, PasswordHash: &nh}); err != nil {
					return err
				}
			}
		}
		if err := q.TouchMemberLogin(ctx, m.ID); err != nil {
			return err
		}
		return s.startMemberSession(ctx, q, m.ID)
	})
	if err != nil {
		return nil, err
	}
	return apigen.MemberLogin200JSONResponse{OkWithSessionJSONResponse: apigen.OkWithSessionJSONResponse{Body: ok()}}, nil
}

// MemberLogout: POST /api/member/logout
func (h *handlers) MemberLogout(ctx context.Context, _ apigen.MemberLogoutRequestObject) (apigen.MemberLogoutResponseObject, error) {
	s := h.s
	if tok := infoFrom(ctx).memberToken; tok != "" && auth.PlausibleToken(tok) {
		if err := s.q.DeleteMemberSession(ctx, auth.HashToken(tok)); err != nil {
			return nil, err
		}
	}
	infoFrom(ctx).addCookie(s.sessionCookie(memberCookie, "", -1))
	return apigen.MemberLogout200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}

// GetMemberSession: GET /api/member/session
func (h *handlers) GetMemberSession(ctx context.Context, _ apigen.GetMemberSessionRequestObject) (apigen.GetMemberSessionResponseObject, error) {
	m, err := h.s.memberSession(ctx)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return apigen.GetMemberSession200JSONResponse{Session: nil}, nil
	}
	return apigen.GetMemberSession200JSONResponse{Session: &apigen.Session{
		MemberId: m.ID, Name: m.Name, FirstName: firstName(m.Name), Email: m.Email, Role: apigen.RoleCustomer,
	}}, nil
}

// GetMemberInvite: GET /api/member/invite?token=…
func (h *handlers) GetMemberInvite(ctx context.Context, req apigen.GetMemberInviteRequestObject) (apigen.GetMemberInviteResponseObject, error) {
	s := h.s
	key := "invite:" + clientIP(ctx)
	if !s.inviteLimit.Allow(key) {
		return nil, errTooManyAttempts
	}
	tok := req.Params.Token
	if !auth.PlausibleToken(tok) {
		return nil, errInviteInvalid
	}
	m, err := s.q.GetMemberByInviteHash(ctx, ptr(auth.HashToken(tok)))
	if isNoRows(err) || (err == nil && !m.Active) {
		return nil, errInviteInvalid
	}
	if err != nil {
		return nil, err
	}
	s.inviteLimit.Undo(key)
	return apigen.GetMemberInvite200JSONResponse{Name: m.Name, Email: m.Email}, nil
}

// MemberActivate: POST /api/member/activate — Passwort setzen über Einladungs-/Reset-Link, danach angemeldet.
func (h *handlers) MemberActivate(ctx context.Context, req apigen.MemberActivateRequestObject) (apigen.MemberActivateResponseObject, error) {
	s := h.s
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	if err := auth.CheckNewPassword(req.Body.Pass); err != nil {
		return nil, policyErr(err)
	}
	key := "invite:" + clientIP(ctx)
	if !s.inviteLimit.Allow(key) {
		return nil, errTooManyAttempts
	}
	if !auth.PlausibleToken(req.Body.Token) {
		return nil, errInviteInvalid
	}
	// Erst Token prüfen, dann (teuer) hashen; das UPDATE unten prüft atomar erneut.
	if inv, err := s.q.GetMemberByInviteHash(ctx, ptr(auth.HashToken(req.Body.Token))); isNoRows(err) || (err == nil && !inv.Active) {
		return nil, errInviteInvalid
	} else if err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(req.Body.Pass)
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		id, err := q.ActivateMemberByInvite(ctx, store.ActivateMemberByInviteParams{
			InviteHash: ptr(auth.HashToken(req.Body.Token)), PasswordHash: &hash,
		})
		if isNoRows(err) {
			return errInviteInvalid
		}
		if err != nil {
			return err
		}
		// Alte Sitzungen (z. B. nach Passwort-Reset) beenden
		if err := q.DeleteMemberSessionsForMember(ctx, id); err != nil {
			return err
		}
		if err := s.audit(ctx, q, actor{"member", id, ""}, "member.activate", "member", id, nil); err != nil {
			return err
		}
		return s.startMemberSession(ctx, q, id)
	})
	if err != nil {
		return nil, err
	}
	s.inviteLimit.Undo(key) // erfolgreiche Aktivierung zählt nicht gegen das Limit
	return apigen.MemberActivate200JSONResponse{OkWithSessionJSONResponse: apigen.OkWithSessionJSONResponse{Body: ok()}}, nil
}

// ChangeMemberPassword: POST /api/member/password
func (h *handlers) ChangeMemberPassword(ctx context.Context, req apigen.ChangeMemberPasswordRequestObject) (apigen.ChangeMemberPasswordResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	if err := auth.CheckNewPassword(req.Body.New); err != nil {
		return nil, policyErr(err)
	}
	key := "member-pw:" + m.ID
	if !s.loginUserLimit.Allow(key) {
		return nil, errTooManyAttempts
	}
	if okPw, _ := auth.VerifyPassword(req.Body.Current, m.PasswordHash); !okPw {
		return nil, Fail(400, "Das aktuelle Passwort ist falsch.")
	}
	s.loginUserLimit.Reset(key)
	hash, err := auth.HashPassword(req.Body.New)
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.SetMemberPassword(ctx, store.SetMemberPasswordParams{ID: m.ID, PasswordHash: &hash}); err != nil {
			return err
		}
		// andere Geräte abmelden, dieses behalten
		if err := q.DeleteOtherMemberSessions(ctx, store.DeleteOtherMemberSessionsParams{
			MemberID: m.ID, TokenHash: auth.HashToken(infoFrom(ctx).memberToken),
		}); err != nil {
			return err
		}
		return s.audit(ctx, q, memberActor(m), "member.password", "member", m.ID, nil)
	})
	if err != nil {
		return nil, err
	}
	return apigen.ChangeMemberPassword200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}

// UpdateMemberProfile: POST /api/member/profile (nur Telefon, wie die Mock-API)
func (h *handlers) UpdateMemberProfile(ctx context.Context, req apigen.UpdateMemberProfileRequestObject) (apigen.UpdateMemberProfileResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	var phone string
	if req.Body != nil {
		phone = optText(req.Body.Phone, 30)
	}
	if !validPhone(phone) {
		return nil, Fail(400, "Bitte gib eine gültige Telefonnummer an.")
	}
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.UpdateMemberPhone(ctx, store.UpdateMemberPhoneParams{ID: m.ID, Phone: phone}); err != nil {
			return err
		}
		return s.audit(ctx, q, memberActor(m), "member.profile", "member", m.ID, map[string]any{"fields": []string{"phone"}})
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateMemberProfile200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}

func ptr[T any](v T) *T { return &v }

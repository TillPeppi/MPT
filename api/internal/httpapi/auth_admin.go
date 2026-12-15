package httpapi

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"mpt/api/internal/apigen"
	"mpt/api/internal/auth"
	"mpt/api/internal/store"
)

var usernameRe = regexp.MustCompile(`^[a-z0-9._-]{3,30}$`)

func toAdminAccount(a store.Admin) apigen.AdminAccount {
	perms := make([]apigen.AdminPermission, 0, len(a.Permissions))
	for _, p := range a.Permissions {
		perms = append(perms, apigen.AdminPermission(p))
	}
	return apigen.AdminAccount{
		Id: a.ID, Username: a.Username, Name: a.Name, Active: a.Active,
		CreatedAt: tsStr(a.CreatedAt), MustChangePassword: a.MustChangePassword,
		Role: apigen.AdminRole(a.Role), Permissions: perms,
	}
}

func toAdminSession(a store.Admin) apigen.AdminSession {
	eff := effectivePerms(a)
	perms := make([]apigen.AdminPermission, 0, len(eff))
	for _, p := range eff {
		perms = append(perms, apigen.AdminPermission(p))
	}
	return apigen.AdminSession{
		Id: a.ID, Username: a.Username, Name: a.Name, MustChangePassword: a.MustChangePassword,
		Role: apigen.AdminRole(a.Role), Permissions: perms,
	}
}

// parseRole / parsePerms prüfen die Werte gegen die erlaubten Enums (oapi-codegen prüft keine Enums).
func parseRole(r *apigen.AdminRole, def string) (string, error) {
	if r == nil {
		return def, nil
	}
	if !r.Valid() {
		return "", Fail(400, "Ungültige Rolle.")
	}
	return string(*r), nil
}

func parsePerms(p *[]apigen.AdminPermission, def []string) ([]string, error) {
	if p == nil {
		return def, nil
	}
	out := []string{}
	for _, v := range *p {
		if !v.Valid() {
			return nil, Fail(400, "Ungültiges Recht.")
		}
		if !slices.Contains(out, string(v)) {
			out = append(out, string(v))
		}
	}
	slices.Sort(out)
	return out, nil
}

func (s *Server) startAdminSession(ctx context.Context, q *store.Queries, adminID string) error {
	tok, hash, err := auth.NewToken()
	if err != nil {
		return err
	}
	if err := q.CreateAdminSession(ctx, store.CreateAdminSessionParams{
		TokenHash: hash, AdminID: adminID, ExpiresAt: pgTS(time.Now().Add(s.cfg.AdminSessionTTL)), // echte Zeit: die DB prüft gegen now()
	}); err != nil {
		return err
	}
	infoFrom(ctx).addCookie(s.sessionCookie(adminCookie, tok, int(s.cfg.AdminSessionTTL.Seconds())))
	return nil
}

// AdminLogin: POST /api/admin/login
func (h *handlers) AdminLogin(ctx context.Context, req apigen.AdminLoginRequestObject) (apigen.AdminLoginResponseObject, error) {
	s := h.s
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	username := strings.ToLower(cleanText(req.Body.Username, 60))
	done, allowed := s.loginGate(ctx, "admin", username)
	if !allowed {
		return nil, errTooManyAttempts
	}
	a, err := s.q.GetAdminByUsername(ctx, username)
	var stored *string
	switch {
	case err == nil:
		stored = a.PasswordHash
	case !isNoRows(err):
		return nil, err
	}
	okPw, rehash := auth.VerifyPassword(req.Body.Pass, stored)
	if err != nil || !okPw || !a.Active {
		done(false)
		return nil, Fail(http.StatusUnauthorized, "Benutzername oder Passwort stimmt nicht.")
	}
	done(true)

	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if rehash {
			if nh, err := auth.HashPassword(req.Body.Pass); err == nil {
				if err := q.SetAdminPassword(ctx, store.SetAdminPasswordParams{ID: a.ID, PasswordHash: &nh, MustChangePassword: a.MustChangePassword}); err != nil {
					return err
				}
			}
		}
		if err := q.TouchAdminLogin(ctx, a.ID); err != nil {
			return err
		}
		if err := s.audit(ctx, q, adminActor(a), "admin.login", "admin", a.ID, nil); err != nil {
			return err
		}
		return s.startAdminSession(ctx, q, a.ID)
	})
	if err != nil {
		return nil, err
	}
	return apigen.AdminLogin200JSONResponse{OkWithSessionJSONResponse: apigen.OkWithSessionJSONResponse{Body: ok()}}, nil
}

// AdminLogout: POST /api/admin/logout
func (h *handlers) AdminLogout(ctx context.Context, _ apigen.AdminLogoutRequestObject) (apigen.AdminLogoutResponseObject, error) {
	s := h.s
	if tok := infoFrom(ctx).adminToken; tok != "" && auth.PlausibleToken(tok) {
		if err := s.q.DeleteAdminSession(ctx, auth.HashToken(tok)); err != nil {
			return nil, err
		}
	}
	infoFrom(ctx).addCookie(s.sessionCookie(adminCookie, "", -1))
	return apigen.AdminLogout200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}

// GetAdminSession: GET /api/admin/session
func (h *handlers) GetAdminSession(ctx context.Context, _ apigen.GetAdminSessionRequestObject) (apigen.GetAdminSessionResponseObject, error) {
	a, err := h.s.adminSession(ctx)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return apigen.GetAdminSession200JSONResponse{Session: nil}, nil
	}
	sess := toAdminSession(*a)
	return apigen.GetAdminSession200JSONResponse{Session: &sess}, nil
}

// ChangeAdminPassword: POST /api/admin/password (auch mit Startpasswort erlaubt)
func (h *handlers) ChangeAdminPassword(ctx context.Context, req apigen.ChangeAdminPasswordRequestObject) (apigen.ChangeAdminPasswordResponseObject, error) {
	s := h.s
	a, err := s.requireAdminAllowInitial(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	if err := auth.CheckNewPassword(req.Body.New); err != nil {
		return nil, policyErr(err)
	}
	key := "admin-pw:" + a.ID
	if !s.loginUserLimit.Allow(key) {
		return nil, errTooManyAttempts
	}
	if okPw, _ := auth.VerifyPassword(req.Body.Current, a.PasswordHash); !okPw {
		return nil, Fail(400, "Das aktuelle Passwort ist falsch.")
	}
	s.loginUserLimit.Reset(key)
	if req.Body.New == req.Body.Current {
		return nil, Fail(400, "Das neue Passwort muss sich vom alten unterscheiden.")
	}
	hash, err := auth.HashPassword(req.Body.New)
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.SetAdminPassword(ctx, store.SetAdminPasswordParams{ID: a.ID, PasswordHash: &hash, MustChangePassword: false}); err != nil {
			return err
		}
		if err := q.DeleteOtherAdminSessions(ctx, store.DeleteOtherAdminSessionsParams{
			AdminID: a.ID, TokenHash: auth.HashToken(infoFrom(ctx).adminToken),
		}); err != nil {
			return err
		}
		return s.audit(ctx, q, adminActor(a), "admin.password", "admin", a.ID, nil)
	})
	if err != nil {
		return nil, err
	}
	return apigen.ChangeAdminPassword200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}

// ListAdminAccounts: GET /api/admin/accounts (nur Chef)
func (h *handlers) ListAdminAccounts(ctx context.Context, _ apigen.ListAdminAccountsRequestObject) (apigen.ListAdminAccountsResponseObject, error) {
	if _, err := h.s.requireAdmin(ctx, permOwner); err != nil {
		return nil, err
	}
	rows, err := h.s.q.ListAdmins(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.AdminAccount, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAdminAccount(a))
	}
	return apigen.ListAdminAccounts200JSONResponse{Accounts: out}, nil
}

// CreateAdminAccount: POST /api/admin/accounts (nur Chef). Ohne Rolle: Trainer ohne Zusatzrechte.
func (h *handlers) CreateAdminAccount(ctx context.Context, req apigen.CreateAdminAccountRequestObject) (apigen.CreateAdminAccountResponseObject, error) {
	s := h.s
	me, err := s.requireAdmin(ctx, permOwner)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	b := req.Body
	username := strings.ToLower(cleanText(b.Username, 30))
	if !usernameRe.MatchString(username) {
		return nil, Fail(400, "Der Benutzername braucht 3 bis 30 Zeichen (Kleinbuchstaben, Ziffern, Punkt, Bindestrich).")
	}
	name, err := reqText(&b.Name, "einen Namen", 80)
	if err != nil {
		return nil, err
	}
	role, err := parseRole(b.Role, roleTrainer)
	if err != nil {
		return nil, err
	}
	perms, err := parsePerms(b.Permissions, []string{})
	if err != nil {
		return nil, err
	}
	if err := auth.CheckNewPassword(b.Password); err != nil {
		return nil, policyErr(err)
	}
	hash, err := auth.HashPassword(b.Password)
	if err != nil {
		return nil, err
	}
	var created store.Admin
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		created, err = q.CreateAdmin(ctx, store.CreateAdminParams{
			Username: username, Name: name, PasswordHash: &hash, Role: role, Permissions: perms,
		})
		if isUniqueViolation(err) {
			return Fail(http.StatusConflict, "Diesen Benutzernamen gibt es schon.")
		}
		if err != nil {
			return err
		}
		return s.audit(ctx, q, adminActor(me), "admin.create", "admin", created.ID,
			map[string]any{"username": username, "role": role, "permissions": perms})
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateAdminAccount201JSONResponse{AdminAccountOneJSONResponse: apigen.AdminAccountOneJSONResponse{Account: toAdminAccount(created)}}, nil
}

// UpdateAdminAccount: PATCH /api/admin/accounts/{id} (nur Chef)
// Regeln: eigenes Konto nicht deaktivieren/herabstufen; es bleibt immer mindestens ein aktiver Chef.
// Deaktivieren oder fremdes Passwort zurücksetzen beendet die Sitzungen des Kontos.
func (h *handlers) UpdateAdminAccount(ctx context.Context, req apigen.UpdateAdminAccountRequestObject) (apigen.UpdateAdminAccountResponseObject, error) {
	s := h.s
	me, err := s.requireAdmin(ctx, permOwner)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	b := req.Body
	var newHash *string
	if b.Password != nil && *b.Password != "" {
		if err := auth.CheckNewPassword(*b.Password); err != nil {
			return nil, policyErr(err)
		}
		hh, err := auth.HashPassword(*b.Password)
		if err != nil {
			return nil, err
		}
		newHash = &hh
	}
	var updated store.Admin
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.LockAdmins(ctx); err != nil {
			return err
		}
		a, err := q.GetAdminByIDForUpdate(ctx, req.Id)
		if isNoRows(err) {
			return Fail(http.StatusNotFound, "Konto nicht gefunden.")
		}
		if err != nil {
			return err
		}
		self := a.ID == me.ID
		changed := []string{}
		name, active := a.Name, a.Active
		if b.Name != nil {
			if name, err = reqText(b.Name, "einen Namen", 80); err != nil {
				return err
			}
			changed = append(changed, "name")
		}
		role, err := parseRole(b.Role, a.Role)
		if err != nil {
			return err
		}
		perms, err := parsePerms(b.Permissions, a.Permissions)
		if err != nil {
			return err
		}
		if role != a.Role {
			changed = append(changed, "role")
		}
		if b.Permissions != nil {
			changed = append(changed, "permissions")
		}
		if b.Active != nil {
			active = *b.Active
			changed = append(changed, "active")
		}
		if self && !active {
			return Fail(400, "Du kannst dein eigenes Konto nicht deaktivieren.")
		}
		if self && role != roleOwner {
			return Fail(400, "Du kannst dir die Chef-Rolle nicht selbst entziehen.")
		}
		if a.Role == roleOwner && a.Active && (!active || role != roleOwner) {
			n, err := q.CountActiveOwnersExcept(ctx, a.ID)
			if err != nil {
				return err
			}
			if n == 0 {
				return Fail(400, "Es muss mindestens ein aktives Chef-Konto bleiben.")
			}
		}
		updated, err = q.UpdateAdmin(ctx, store.UpdateAdminParams{ID: a.ID, Name: name, Active: active, Role: role, Permissions: perms})
		if err != nil {
			return err
		}
		if newHash != nil {
			if err := q.SetAdminPassword(ctx, store.SetAdminPasswordParams{ID: a.ID, PasswordHash: newHash, MustChangePassword: !self}); err != nil {
				return err
			}
			updated.MustChangePassword = !self
			changed = append(changed, "password")
			if !self {
				if err := q.DeleteAdminSessions(ctx, a.ID); err != nil {
					return err
				}
			}
		}
		if !active || role != a.Role || b.Permissions != nil {
			// Rechte geändert/deaktiviert: Sitzungen beenden (wirkt sofort, auch wenn Rechte je Request neu gelesen werden)
			if !self {
				if err := q.DeleteAdminSessions(ctx, a.ID); err != nil {
					return err
				}
			}
		}
		return s.audit(ctx, q, adminActor(me), "admin.update", "admin", a.ID, map[string]any{"fields": changed})
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateAdminAccount200JSONResponse{AdminAccountOneJSONResponse: apigen.AdminAccountOneJSONResponse{Account: toAdminAccount(updated)}}, nil
}

package httpapi

// Öffentlich: Kontaktformular (POST /api/contact). Validierung wie web/lib/contact.ts, Rate-Limit je IP,
// Honeypot `website`. Die Nachricht landet in contact_messages (Mail-Versand folgt in Schritt 12).

import (
	"context"
	"encoding/json"
	"regexp"
	"time"
	"unicode/utf8"

	"mpt/api/internal/apigen"
	"mpt/api/internal/auth"
	"mpt/api/internal/store"
)

// contentContactLimit: höchstens 5 Kontaktanfragen je IP und 10 Minuten (zählt auch Honeypot- und Fehlversuche).
var contentContactLimit = auth.NewLimiter(5, 10*time.Minute)

// Erlaubte Formularfelder (Schlüssel = deutsche Feldbezeichnung) mit maximaler Länge.
var contentContactLimits = map[string]int{
	"Name": 120, "E-Mail": 200, "Telefon": 60, "Unternehmen": 160, "Mitarbeitende": 30,
	"Wunschtermin": 20, "Uhrzeit": 10, "Betreff": 200, "Nachricht": 5000,
}

var contentContactEmailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]{2,}$`)

func contactFail(status int, msg string) apigen.PostContactResponseObject {
	return apigen.PostContactdefaultJSONResponse{StatusCode: status, Body: apigen.ContactError{Ok: false, Error: msg}}
}

// PostContact: POST /api/contact (öffentlich)
func (h *handlers) PostContact(ctx context.Context, req apigen.PostContactRequestObject) (apigen.PostContactResponseObject, error) {
	key := "contact:" + clientIP(ctx)
	if !contentContactLimit.Allow(key) {
		return contactFail(429, "Zu viele Anfragen. Bitte versuche es später erneut."), nil
	}
	// Allow zählt den Versuch bereits (jede Anfrage zählt, auch erfolgreiche)
	if req.Body == nil {
		return contactFail(400, "Ungültige Anfrage."), nil
	}
	b := req.Body

	doc, err := h.s.q.GetSiteDoc(ctx)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	known := false
	if err == nil {
		for _, f := range contentMaps(contentArr(doc.Forms)) {
			if id, _ := f["id"].(string); id == b.FormId && id != "" {
				known = true
			}
		}
	}
	if !known {
		return contactFail(400, "Unbekanntes Formular."), nil
	}
	if !b.Consent {
		return contactFail(400, "Bitte stimme der Datenschutzerklärung zu."), nil
	}
	fields := map[string]string{}
	for k, raw := range b.Fields {
		limit, ok := contentContactLimits[k]
		if !ok {
			continue
		}
		if v := cleanText(raw, limit); v != "" {
			fields[k] = v
		}
	}
	if fields["Name"] == "" {
		return contactFail(400, "Bitte gib deinen Namen an."), nil
	}
	if e := fields["E-Mail"]; e == "" || !contentContactEmailRe.MatchString(e) || utf8.RuneCountInString(e) > 200 {
		return contactFail(400, "Bitte gib eine gültige E-Mail-Adresse an."), nil
	}

	// Honeypot: Bots füllen das versteckte Feld. Wir tun so, als wäre alles gut, speichern aber nichts.
	if b.Website != nil && *b.Website != "" {
		return apigen.PostContact200JSONResponse{OkJSONResponse: apigen.OkJSONResponse{Ok: true}}, nil
	}

	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		return q.InsertContactMessage(ctx, store.InsertContactMessageParams{FormID: b.FormId, Fields: raw, Ip: clientIP(ctx)})
	})
	if err != nil {
		return nil, err
	}
	return apigen.PostContact200JSONResponse{OkJSONResponse: apigen.OkJSONResponse{Ok: true}}, nil
}

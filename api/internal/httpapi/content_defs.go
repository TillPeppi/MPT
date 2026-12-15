package httpapi

// Felddefinitionen: Seitenabschnitte (Blöcke), Sammlungen, Einstellungs-Abschnitte (Port von web/lib/admin-schema.ts).

var (
	cHead = []cf{
		fText("eyebrow", "Überzeile", 0, false),
		fArea("title", "Titel", 300),
		fArea("text", "Text", 2000),
	}
	cEyebrowTitle = cHead[:2]
)

func cCTA(n string) []cf {
	return []cf{fText("cta"+n+"Label", "Button "+n+": Text", 0, false), fLink("cta"+n+"Href", "Button "+n+": Link")}
}

func cJoin(parts ...[]cf) []cf {
	var out []cf
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// contentBlockFields: erlaubte Daten je Block-Typ.
var contentBlockFields = map[string][]cf{
	"hero":    cJoin(cHead, []cf{fImage("image", "Bild", false)}, cCTA("1"), cCTA("2"), []cf{fToggle("showStatus", "Live-Öffnungsstatus anzeigen")}),
	"marquee": {fStrings("items", "Begriffe")},
	"usp":     cJoin(cHead, []cf{fList("items", "Punkte", 0, fText("title", "Titel", 0, false), fArea("text", "Text", 0))}),
	"offers": cJoin(cHead, []cf{
		fList("items", "Kacheln", 0,
			fText("title", "Titel", 0, false), fArea("text", "Text", 0), fText("meta", "Preis / Info", 0, false),
			fText("tag", "Badge", 0, false), fImage("image", "Bild", false), fLink("href", "Link")),
		fStrings("tags", "Filter-Begriffe"),
	}),
	"schedule": cJoin(cHead, []cf{
		fDays("days", "Angezeigte Tage"), fText("category", "Nur Kategorie (optional)", 0, false), fText("formId", "Buchungs-Formular (ID)", 0, false),
	}),
	"pricing": cJoin(cHead, []cf{
		fText("featuresTitle", "Überschrift der Merkmalsliste", 0, false),
		fList("items", "Angebote", 0,
			fText("name", "Name", 0, false), fText("pricePrefix", "Zusatz vor dem Preis", 0, false), fText("price", "Preis", 0, false),
			fText("unit", "Einheit / Laufzeit", 0, false), fText("old", "Alter Preis (durchgestrichen)", 0, false), fText("badge", "Badge", 0, false),
			fToggle("highlight", "Hervorheben"), fArea("features", "Was bekommst du?", 0), fText("ctaLabel", "Button: Text", 0, false), fLink("ctaHref", "Button: Ziel")),
		fList("codes", "Rabattcodes", 0, fText("code", "Code", 0, false), fText("text", "Beschreibung", 0, false)),
		fArea("note", "Hinweis", 1000),
	}),
	"team":    cJoin(cHead, []cf{fNumber("limit", "Höchstanzahl", 1, 50, true)}),
	"reviews": cJoin(cEyebrowTitle, []cf{fLink("link", "Link zum Google-Profil")}),
	"hours":   cEyebrowTitle,
	"stories": cJoin(cHead, []cf{fNumber("limit", "Höchstanzahl", 1, 50, true)}),
	"instagram": cJoin(cEyebrowTitle, []cf{
		fLink("link", "Profil-Link"),
		fList("items", "Beiträge", 0,
			fImage("image", "Bild", true), fText("caption", "Titel", 0, false), fSelect("type", "Typ", false, "post", "reel"), fLink("href", "Link zum Beitrag (leer = Profil)")),
	}),
	"blog":      cJoin(cEyebrowTitle, []cf{fNumber("limit", "Anzahl Beiträge", 1, 50, true), fText("tag", "Nur Tag (optional)", 0, false)}),
	"textmedia": cJoin(cHead, []cf{fImage("image", "Bild", false), fStrings("bullets", "Stichpunkte"), fText("ctaLabel", "Button: Text", 0, false), fLink("ctaHref", "Button: Link")}),
	"steps":     cJoin(cHead, []cf{fList("items", "Schritte", 0, fText("title", "Titel", 0, false), fArea("text", "Text", 0), fText("meta", "Label", 0, false))}),
	"events":    cJoin(cHead, []cf{fSelect("type", "Nur Typ", false, "", "Liga", "Turnier", "Event"), fText("formId", "Anmelde-Formular (ID)", 0, false)}),
	"leaderboard": cJoin(cEyebrowTitle, []cf{
		fNumber("topN", "Kacheln: Plätze pro Kachel", 1, 20, true), fText("challengeId", "Podium / Tabelle: Challenge-ID", 0, false),
	}),
	"gift":    {fArea("title", "Titel", 0), fArea("text", "Text", 0), fImage("image", "Bild", false), fStrings("amounts", "Beträge"), fText("ctaLabel", "Button", 0, false)},
	"cta":     {fArea("title", "Titel", 0), fArea("text", "Text", 0), fText("ctaLabel", "Button: Text", 0, false), fLink("ctaHref", "Button: Link")},
	"contact": cJoin(cHead, []cf{fText("formId", "Formular (ID)", 0, false), fToggle("showHours", "Öffnungszeiten zeigen"), fToggle("showInfo", "Adresse & Kontakt zeigen")}),
	"shop":    cJoin(cHead, []cf{fText("category", "Nur Kategorie (optional)", 0, false), fNumber("limit", "Höchstanzahl", 1, 100, true)}),
	"gallery": cJoin(cHead, []cf{fImages("images", "Bilder (3)")}),
}

// contentCollection: Sammlung mit Rechten, Feldern und Speicherart.
type contentCollection struct {
	perm   perm
	prefix string // ID-Präfix neuer Einträge (nur für collection_items)
	fields []cf
}

var contentCollections = map[string]contentCollection{
	"courses": {perm: permContent, prefix: "co", fields: []cf{
		fText("title", "Kursname", 0, true),
		fSelect("day", "Tag", true, "1", "2", "3", "4", "5", "6", "0"),
		fTime("start", "Start", true), fTime("end", "Ende", false),
		fText("trainer", "Trainer*in", 0, false), fText("category", "Kategorie", 0, false),
		fNumber("spots", "Plätze", 0, 100, true),
		fAllowed("allowed", "Wer darf buchen?"),
	}},
	"team": {perm: permContent, prefix: "tm", fields: []cf{
		fText("name", "Name", 0, true), fText("role", "Rolle", 0, false), fImage("image", "Foto", false),
		fSelect("fit", "Bildausschnitt", false, "contain", "cover"),
		fSelect("focus", "Fokus beim Füllen", false, "0%", "20%", "50%", "100%"),
		fArea("bio", "Bio", 0), fArea("tags", "Schwerpunkte", 0), fToggle("hiring", "Als offene Stelle anzeigen"),
	}},
	"reviews": {perm: permContent, prefix: "r", fields: []cf{
		fText("name", "Name", 0, true), fSelect("rating", "Sterne", true, "5", "4", "3", "2", "1"),
		{k: "text", l: "Text", t: "textarea", req: true},
		fDate("date", "Datum", false), fSelect("source", "Quelle", false, "Google", "Website", "Instagram"),
	}},
	"stories": {perm: permContent, prefix: "s", fields: []cf{
		fText("name", "Name, Alter", 0, true), fText("goal", "Ziel", 0, false), fText("duration", "Dauer", 0, false),
		fImage("beforeImg", "Vorher-Foto", false), fImage("afterImg", "Nachher-Foto", false),
		fArea("quote", "Zitat", 0), fArea("stats", "Ergebnisse", 0),
	}},
	"posts": {perm: permContent, prefix: "p", fields: []cf{
		fText("title", "Titel", 0, true), fText("slug", "URL-Slug", 0, false),
		fSelect("status", "Status", false, "draft", "published"),
		fDate("date", "Veröffentlichungsdatum", true), fImage("cover", "Titelbild", false),
		fArea("excerpt", "Kurzbeschreibung", 400), fArea("body", "Inhalt", 60_000), fArea("tags", "Tags", 0),
		fNumber("readMin", "Lesezeit (Min.)", 1, 120, true),
		fText("seoTitle", "SEO-Titel", 70, false), fArea("seoDesc", "SEO-Beschreibung", 170),
	}},
	"events": {perm: permContent, prefix: "e", fields: []cf{
		fText("title", "Titel", 0, true), fSelect("type", "Typ", false, "Liga", "Turnier", "Event"),
		fDate("date", "Datum", true), fTime("time", "Uhrzeit", false), fArea("desc", "Beschreibung", 0),
		fText("price", "Preis", 0, false), fNumber("spots", "Plätze", 0, 1000, true), fNumber("booked", "Angemeldet", 0, 1000, true),
		fImage("image", "Bild", false),
	}},
	"challenges": {perm: permContent, prefix: "c", fields: []cf{
		fText("title", "Titel", 0, true), fText("icon", "Icon (Emoji)", 8, false), fText("category", "Kategorie", 0, false),
		fMonth("month", "Monat", true), fArea("desc", "Beschreibung / Regeln", 0), fText("metric", "Messgröße", 0, false),
		fSelect("format", "Wert-Format", false, "number", "time"), fText("unit", "Einheit (bei Zahl, z. B. kg)", 0, false),
		fSelect("sort", "Sortierung", false, "desc", "asc"),
		fList("entries", "Ergebnisse", 200, fText("name", "Name", 0, true), fNumberFree("value", "Wert")),
	}},
	"products": {perm: permShop, fields: []cf{
		fText("name", "Name", 0, true), fText("category", "Kategorie", 0, false),
		fNumber("price", "Preis (€)", 0, 10_000, false), fText("unit", "Einheit", 0, false), fImage("image", "Bild", false),
		fArea("desc", "Beschreibung", 0), fArea("variants", "Varianten", 0), fText("badge", "Badge", 0, false),
		fToggle("active", "Im Shop sichtbar"), fToggle("soldOut", "Ausverkauft"),
	}},
	"news": {perm: permNews, fields: []cf{
		fText("title", "Titel", 0, true), {k: "text", l: "Text", t: "textarea", req: true, max: 2000},
		fImage("image", "Bild", false), fLink("link", "Link"),
		fDatetime("publishAt", "Veröffentlichen ab", true),
		fSelect("audience", "Zielgruppe", false, "all", "group", "members"),
		fStrings("groups", "Gruppen"), fMemberIDs("memberIds", "Mitglieder"),
	}},
}

var contentRecapQuestionFields = []cf{
	fText("id", "ID (Kennung)", 40, true), fText("label", "Frage", 300, true),
	fSelect("type", "Antwortart", false, "yesno", "scale", "text"), fToggle("required", "Pflichtfrage"),
	fSelect("score", "Zählt zu Score-Teil", false, "", "training", "schlaf", "ernaehrung", "energie"),
	fText("section", "Überschrift der Gruppe", 0, false),
}

// contentSections: Einstellungs-Abschnitte (Pfade relativ zu {settings, forms}).
var contentSections = map[string][]cf{
	"studio": {
		fText("settings.name", "Name des Studios", 0, true), fText("settings.short", "Kurzname", 12, true), fText("settings.tagline", "Slogan", 0, false),
		fText("settings.contact.street", "Straße und Hausnummer", 0, false), fText("settings.contact.zip", "PLZ", 10, false),
		fText("settings.contact.city", "Ort", 0, false), fText("settings.contact.phone", "Telefon", 30, false), fText("settings.contact.email", "E-Mail", 0, false),
		fLink("settings.social.instagram", "Instagram-Link"), fLink("settings.social.facebook", "Facebook-Link"), fLink("settings.social.whatsapp", "WhatsApp-Kanal-Link"),
		fText("settings.header.ctaLabel", "Header-Button: Text", 0, false), fLink("settings.header.ctaHref", "Header-Button: Link"),
		fText("settings.demoNote", "Demo-Hinweis (Footer)", 0, false),
	},
	"hours": {},
	"seo": {
		fText("settings.seo.title", "Standard-Titel", 70, true), fArea("settings.seo.description", "Standard-Beschreibung", 170),
		fImage("settings.seo.image", "Vorschaubild (Social Media)", false),
	},
	"forms": {
		fText("settings.booking.recipients", "Empfänger: Buchungs- und Terminanfragen", 0, false),
		fText("settings.shop.recipients", "Empfänger: Shop-Anfragen", 0, false),
		fArea("settings.shop.pickupNote", "Hinweis zur Abholung im Shop", 500),
		fList("forms", "Formulare", 20,
			fText("id", "ID", 40, true), fText("name", "Name (intern)", 0, true), fText("recipients", "E-Mail-Empfänger", 0, false),
			fStrings("subjects", "Betreff-Auswahl"),
			fToggle("fields.phone", "Feld: Telefon"), fToggle("fields.company", "Feld: Unternehmen"), fToggle("fields.employees", "Feld: Mitarbeitende"),
			fToggle("fields.date", "Feld: Wunschtermin"), fToggle("fields.message", "Feld: Nachricht"),
			fText("submitLabel", "Button-Text", 0, false), fArea("successText", "Text nach dem Absenden", 0), fArea("autoReply", "Automatische Antwort (Mail)", 0)),
	},
	"legal": {
		fArea("settings.legal.impressum", "Impressum", 60_000), fArea("settings.legal.datenschutz", "Datenschutzerklärung", 60_000),
		fArea("settings.legal.agb", "AGB", 60_000), fArea("settings.legal.widerruf", "Widerruf", 60_000),
	},
	"booking": {
		fNumber("settings.booking.cancelHours", "Stornofrist (Stunden vor Kursbeginn)", 0, 168, true),
		fNumber("settings.booking.weeksAhead", "Buchungsfenster (Wochen im Voraus)", 1, 52, true),
		fNumber("settings.booking.maxSeries", "Maximale Serienlänge (Wochen)", 1, 52, true),
		fToggle("settings.booking.waitlistAutoPromote", "Warteliste rückt automatisch nach"),
	},
	"appointments": {
		fText("settings.appointments.types.pt.label", "Bezeichnung Personal Training", 0, true),
		fNumber("settings.appointments.types.pt.minutes", "Dauer Personal Training (Minuten)", 10, 240, true),
		fText("settings.appointments.types.pt.text", "Beschreibung Personal Training", 0, false),
		fText("settings.appointments.types.checkup.label", "Bezeichnung Check-up", 0, true),
		fNumber("settings.appointments.types.checkup.minutes", "Dauer Check-up (Minuten)", 10, 240, true),
		fText("settings.appointments.types.checkup.text", "Beschreibung Check-up", 0, false),
		fNumber("settings.appointments.minLeadHours", "Frühester Wunschtermin (Stunden ab jetzt)", 0, 336, true),
		fNumber("settings.appointments.daysAhead", "Wunschtermine höchstens (Tage im Voraus)", 1, 365, true),
	},
	"recap": {
		fNumber("settings.recap.maxSessions", "Gewertete Einheiten pro Woche (höchstens)", 1, 14, true),
		fNumber("settings.recap.scale.min", "Skala: kleinster Wert", 0, 5, true),
		fNumber("settings.recap.scale.max", "Skala: größter Wert", 2, 20, true),
		fNumbers("settings.recap.scale.skip", "Skala: ausgelassene Werte"),
		fNumber("settings.recap.weights.training", "Gewicht Training", 0, 10, false),
		fNumber("settings.recap.weights.schlaf", "Gewicht Schlaf", 0, 10, false),
		fNumber("settings.recap.weights.ernaehrung", "Gewicht Ernährung", 0, 10, false),
		fNumber("settings.recap.weights.energie", "Gewicht Energie", 0, 10, false),
		fList("settings.recap.questions", "Fragen (Reihenfolge = Reihenfolge in der Liste)", 40, contentRecapQuestionFields...),
	},
	"training": {
		fToggle("settings.training.allowLogDuringSession", "Eintragen während des Trainings erlauben (sonst erst nach dem Auschecken)"),
		fNumber("settings.training.autoCheckoutHours", "Automatisch auschecken nach (Stunden)", 1, 12, true),
	},
	"checkup": {
		fList("settings.checkup.points", "Punkte der Überkopfkniebeuge", 30,
			fText("id", "ID", 30, true), fText("label", "Bezeichnung", 0, true), fText("group", "Gruppe", 0, false)),
	},
}

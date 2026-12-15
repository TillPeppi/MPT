package httpapi

// Teilgenommen-Zählung (Konzept 04.12.2026): Eine gebuchte Einheit zählt, wenn sie vorbei ist und nicht als
// „nicht erschienen“ markiert wurde; eine späte Absage zählt als teilgenommen; dazu alle Trainingslogs.
// Je Tag einmal gezählt. Die Regel selbst steht in den SQL-Abfragen MemSessionDays und MemLastSessions.

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/store"
)

// memberSessionDays: Tage mit Einheiten im Zeitraum [from, to] (Datumswerte um 00:00 UTC).
func (s *Server) memberSessionDays(ctx context.Context, q *store.Queries, memberID string, from, to time.Time) ([]pgtype.Date, error) {
	return q.MemSessionDays(ctx, store.MemSessionDaysParams{
		MemberID: memberID, FromDate: pgDate(from), ToDate: pgDate(to), Tz: s.loc.String(), Now: pgTS(s.now()),
	})
}

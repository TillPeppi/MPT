package httpapi

// Alle Endpunkte aus openapi.yaml sind umgesetzt (Dateien je Bereich). Neue Endpunkte: erst Spec + `make gen`,
// dann die Methode in einer Bereichsdatei ergänzen (sonst baut das Paket nicht).

import "mpt/api/internal/apigen"

// handlers implementiert apigen.StrictServerInterface.
type handlers struct {
	s *Server
}

var _ apigen.StrictServerInterface = (*handlers)(nil)

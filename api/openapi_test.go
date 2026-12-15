package api_test

import (
	"context"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// TestOpenAPISpec prüft openapi.yaml gegen den OpenAPI-3.0-Standard (Refs, Schemas, Beispiele).
func TestOpenAPISpec(t *testing.T) {
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile("openapi.yaml")
	if err != nil {
		t.Fatalf("openapi.yaml laden: %v", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("openapi.yaml ungültig: %v", err)
	}
	ops := 0
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if op.OperationID == "" {
				t.Errorf("Operation ohne operationId")
			}
			ops++
		}
	}
	t.Logf("%d Pfade, %d Operationen", doc.Paths.Len(), ops)
}

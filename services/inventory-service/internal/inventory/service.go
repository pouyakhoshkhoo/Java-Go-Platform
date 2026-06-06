// Package inventory implements the inventory-service (Service B) operations and
// the in-memory stock it manages. The HTTP plumbing (routing, JSON decoding,
// response encoding) is generated from the OpenAPI contract by oapi-codegen;
// this file only implements the generated, fully typed StrictServerInterface.
package inventory

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"sync"
	"time"

	demov1 "github.com/demo/inventory-service/gen/demo/v1"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Service implements demov1.StrictServerInterface. It holds in-memory stock and
// a generated, OTel-instrumented client used for the B -> A catalog callback.
type Service struct {
	catalog demov1.ClientWithResponsesInterface

	mu    sync.Mutex
	stock map[string]int32
}

// compile-time assertion that Service satisfies the generated contract.
var _ demov1.StrictServerInterface = (*Service)(nil)

// NewService builds a Service that calls back into order-service at
// orderBaseURL for catalog lookups. The catalog client is the typed client
// generated from the shared OpenAPI contract; its underlying http.Client is
// wrapped with otelhttp so the W3C traceparent is injected on the B -> A hop
// and the client span nests under the inbound server span.
func NewService(orderBaseURL string) *Service {
	httpClient := &http.Client{
		Transport: otelhttp.NewTransport(http.DefaultTransport),
		Timeout:   5 * time.Second,
	}
	catalog, err := demov1.NewClientWithResponses(orderBaseURL, demov1.WithHTTPClient(httpClient))
	if err != nil {
		// orderBaseURL is static configuration; a parse failure is a fatal misconfig.
		log.Fatalf("invalid order base url %q: %v", orderBaseURL, err)
	}
	return &Service{
		catalog: catalog,
		stock: map[string]int32{
			"SKU-1": 100,
			"SKU-2": 40,
			"SKU-3": 0,
		},
	}
}

// ReserveStock handles POST /api/inventory/reserve. It calls back into A to
// fetch the catalog item (the B -> A hop), then reserves whole packs of stock.
func (s *Service) ReserveStock(ctx context.Context, request demov1.ReserveStockRequestObject) (demov1.ReserveStockResponseObject, error) {
	req := request.Body

	item, err := s.fetchCatalogItem(ctx, req.Sku)
	if err != nil {
		return nil, fmt.Errorf("catalog lookup failed: %w", err)
	}

	resp := s.reserve(req.Sku, req.Quantity, item.PackSize)
	log.Printf("reserve sku=%s qty=%d pack=%d -> reserved=%t remaining=%d",
		req.Sku, req.Quantity, item.PackSize, resp.Reserved, resp.Remaining)
	return demov1.ReserveStock200JSONResponse(resp), nil
}

// GetHealth handles GET /api/inventory/health.
func (s *Service) GetHealth(_ context.Context, _ demov1.GetHealthRequestObject) (demov1.GetHealthResponseObject, error) {
	return demov1.GetHealth200JSONResponse{Status: "UP"}, nil
}

// reserve rounds the requested quantity up to whole packs and decrements stock.
func (s *Service) reserve(sku string, quantity, packSize int32) demov1.ReserveStockResponse {
	if packSize < 1 {
		packSize = 1
	}
	packs := int32(math.Ceil(float64(quantity) / float64(packSize)))
	needed := packs * packSize

	s.mu.Lock()
	defer s.mu.Unlock()
	available := s.stock[sku]
	if needed <= 0 || available < needed {
		return demov1.ReserveStockResponse{Reserved: false, Remaining: available}
	}
	s.stock[sku] = available - needed
	return demov1.ReserveStockResponse{Reserved: true, Remaining: s.stock[sku]}
}

// fetchCatalogItem performs the B -> A REST hop using the generated client. The
// call carries ctx so the outbound client span nests under the server span.
func (s *Service) fetchCatalogItem(ctx context.Context, sku string) (*demov1.CatalogItem, error) {
	resp, err := s.catalog.GetCatalogItemWithResponse(ctx, sku)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode() != http.StatusOK || resp.JSON200 == nil {
		return nil, fmt.Errorf("order-service returned %s", resp.Status())
	}
	return resp.JSON200, nil
}

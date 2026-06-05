// Package inventory implements the inventory-service (Service B) HTTP handlers
// and the in-memory stock it manages.
package inventory

import (
	"context"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"sync"
	"time"

	demov1 "github.com/demo/inventory-service/gen/demo/v1"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const contentTypeJSON = "application/json"

// Canonical Protobuf-JSON mapping: camelCase field names on the wire (matching
// Spring's ProtobufJsonFormatHttpMessageConverter), unknown fields ignored.
var (
	jsonMarshaler   = protojson.MarshalOptions{UseProtoNames: false}
	jsonUnmarshaler = protojson.UnmarshalOptions{DiscardUnknown: true}
)

// Service holds in-memory stock and an OTel-instrumented HTTP client used for
// the B -> A catalog callback.
type Service struct {
	orderBaseURL string
	client       *http.Client

	mu    sync.Mutex
	stock map[string]int32
}

// NewService builds a Service that calls back into order-service at
// orderBaseURL for catalog lookups.
func NewService(orderBaseURL string) *Service {
	return &Service{
		orderBaseURL: orderBaseURL,
		client: &http.Client{
			// otelhttp.NewTransport injects the W3C traceparent on outbound
			// calls and records a client span as a child of the server span.
			Transport: otelhttp.NewTransport(http.DefaultTransport),
			Timeout:   5 * time.Second,
		},
		stock: map[string]int32{
			"SKU-1": 100,
			"SKU-2": 40,
			"SKU-3": 0,
		},
	}
}

// Reserve handles POST /api/inventory/reserve. It calls back into A to fetch
// the catalog item (the B -> A hop), then reserves whole packs of stock.
func (s *Service) Reserve(w http.ResponseWriter, r *http.Request) {
	var req demov1.ReserveStockRequest
	if err := readProtoJSON(r.Body, &req); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}

	item, err := s.fetchCatalogItem(r.Context(), req.GetSku())
	if err != nil {
		http.Error(w, "catalog lookup failed: "+err.Error(), http.StatusBadGateway)
		return
	}

	resp := s.reserve(req.GetSku(), req.GetQuantity(), item.GetPackSize())
	log.Printf("reserve sku=%s qty=%d pack=%d -> reserved=%t remaining=%d",
		req.GetSku(), req.GetQuantity(), item.GetPackSize(), resp.GetReserved(), resp.GetRemaining())
	writeProtoJSON(w, resp)
}

// reserve rounds the requested quantity up to whole packs and decrements stock.
func (s *Service) reserve(sku string, quantity, packSize int32) *demov1.ReserveStockResponse {
	if packSize < 1 {
		packSize = 1
	}
	packs := int32(math.Ceil(float64(quantity) / float64(packSize)))
	needed := packs * packSize

	s.mu.Lock()
	defer s.mu.Unlock()
	available := s.stock[sku]
	if needed <= 0 || available < needed {
		return &demov1.ReserveStockResponse{Reserved: false, Remaining: available}
	}
	s.stock[sku] = available - needed
	return &demov1.ReserveStockResponse{Reserved: true, Remaining: s.stock[sku]}
}

// fetchCatalogItem performs the B -> A REST hop. The request carries r.Context()
// so the outbound client span nests under the inbound server span.
func (s *Service) fetchCatalogItem(ctx context.Context, sku string) (*demov1.CatalogItem, error) {
	url := fmt.Sprintf("%s/api/orders/catalog/%s", s.orderBaseURL, sku)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Accept", contentTypeJSON)

	httpResp, err := s.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1<<20))
		return nil, fmt.Errorf("order-service returned %d: %s", httpResp.StatusCode, string(body))
	}

	var item demov1.CatalogItem
	if err := readProtoJSON(httpResp.Body, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// Health handles GET /api/inventory/health.
func (s *Service) Health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", contentTypeJSON)
	_, _ = w.Write([]byte(`{"status":"UP"}`))
}

func readProtoJSON(r io.Reader, m proto.Message) error {
	data, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return err
	}
	return jsonUnmarshaler.Unmarshal(data, m)
}

func writeProtoJSON(w http.ResponseWriter, m proto.Message) {
	data, err := jsonMarshaler.Marshal(m)
	if err != nil {
		log.Printf("failed to marshal response: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentTypeJSON)
	_, _ = w.Write(data)
}

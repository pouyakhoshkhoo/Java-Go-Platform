// Command server starts the inventory-service (Service B) HTTP server.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	demov1 "github.com/demo/inventory-service/gen/demo/v1"
	"github.com/demo/inventory-service/internal/inventory"
	"github.com/demo/inventory-service/internal/tracing"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func main() {
	ctx := context.Background()

	shutdown, err := tracing.Init(ctx)
	if err != nil {
		log.Fatalf("failed to initialize tracing: %v", err)
	}
	defer func() {
		if err := shutdown(context.Background()); err != nil {
			log.Printf("tracing shutdown error: %v", err)
		}
	}()

	orderBaseURL := getenv("ORDER_BASE_URL", "http://localhost:8080")
	svc := inventory.NewService(orderBaseURL)

	// Routing + JSON (de)serialization is generated from the OpenAPI contract.
	// NewStrictHandler adapts the typed StrictServerInterface (implemented by
	// svc) to net/http; HandlerFromMux registers the generated routes.
	apiHandler := demov1.HandlerFromMux(demov1.NewStrictHandler(svc, nil), http.NewServeMux())

	// otelhttp wraps the whole mux: it extracts the incoming W3C traceparent,
	// starts a server span, and makes the trace context available to handlers.
	handler := otelhttp.NewHandler(apiHandler, "inventory-service",
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			return r.Method + " " + r.URL.Path
		}),
	)

	addr := ":" + getenv("PORT", "8081")
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("inventory-service listening on %s (order base url: %s)", addr, orderBaseURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("server shutdown error: %v", err)
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

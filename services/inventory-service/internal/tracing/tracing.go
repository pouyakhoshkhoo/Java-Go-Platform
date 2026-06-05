// Package tracing wires up the OpenTelemetry SDK for inventory-service.
package tracing

import (
	"context"
	"os"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Init configures a global OpenTelemetry TracerProvider that exports OTLP/HTTP
// to the collector together with a W3C Trace Context propagator. It returns a
// shutdown function that flushes any buffered spans.
func Init(ctx context.Context) (func(context.Context) error, error) {
	// otlptracehttp reads OTEL_EXPORTER_OTLP_ENDPOINT / _TRACES_ENDPOINT from
	// the environment (e.g. http://otel-collector:4318). An http:// scheme is
	// treated as insecure automatically.
	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}

	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName(getenv("OTEL_SERVICE_NAME", "inventory-service")),
			semconv.ServiceVersion(getenv("SERVICE_VERSION", "0.1.0")),
			semconv.DeploymentEnvironment(getenv("DEPLOYMENT_ENVIRONMENT", "demo")),
		),
	)
	if err != nil {
		return nil, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		// Always-on sampling for the demo.
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	otel.SetTracerProvider(tp)

	// W3C Trace Context (+ Baggage) so the Java <-> Go hops join one trace.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return tp.Shutdown, nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

# Prompt — Two interoperating microservices (Java/Spring Boot + Go) with a shared contract and distributed tracing

> **How to use this:** Paste the block below into a coding agent (e.g. Claude Code) at the root of an empty repo. It is written as a directive brief. The primary technical decisions are already made; a documented alternative is included where it matters so the agent doesn't have to guess.

---

## ROLE

You are an expert polyglot backend engineer fluent in modern Java/Spring Boot, idiomatic Go, Protocol Buffers, and OpenTelemetry. Build the project below so that it runs end-to-end with a single `docker compose up`. Write clean, idiomatic code on each side and a thorough `README.md`.

## OBJECTIVE

Build a runnable demo of **two microservices that call each other over REST**, where:

1. The request/response payloads on both sides are generated from **one language-neutral schema (single source of truth)** at build time, so the two services can never drift apart.
2. **OpenTelemetry** is implemented on both sides, `traceId`/`spanId` propagate across the REST calls, and the **full cross-service call chain is visible as one connected trace in Jaeger**.

## SERVICES

- **Service A — `order-service`**: Java 21, Spring Boot 3.x, HTTP port `8080`, base path `/api/orders`.
- **Service B — `inventory-service`**: Go 1.22+, HTTP port `8081`, base path `/api/inventory`.

Both must be containerized.

> Pin the **latest stable** versions at implementation time (Java 21 LTS, latest Spring Boot 3.x, latest Go, latest Buf, latest OpenTelemetry SDKs/Collector, recent Jaeger). The versions named here are baselines as of early 2026 — verify current stable before pinning.

---

## 1) The shared contract (single source of truth)

**Decision — use Protocol Buffers as the contract IDL, serialized as canonical Protobuf-JSON over REST.** This keeps the transport a plain REST/JSON API while the DTO types in both languages are *generated* from one `.proto` source, eliminating drift. It also leaves the door open to switch to gRPC later.

Requirements:

- Put the contract in a top-level `proto/` directory. Define **message types only** (request/response DTOs). Do **not** define gRPC `service` blocks — transport is REST, not gRPC.
- Manage codegen with **Buf** (`buf.yaml` + `buf.gen.yaml`). Running `buf generate` must regenerate:
  - **Java** classes into Service A's source tree (via `protoc-gen-java`).
  - **Go** structs into Service B's module (via `protoc-gen-go`).
- Generated files are build artifacts — **hand-editing them must never be required**.
- **Wire format is JSON using the canonical Protobuf-JSON mapping** (so it reads as a normal REST API):
  - **Java:** register Spring's `ProtobufJsonFormatHttpMessageConverter` (from `spring-web`) so controllers can accept/return generated message types as JSON automatically. (`protobuf-java` + `protobuf-java-util` provide the `JsonFormat` printer/parser underneath.)
  - **Go:** use `google.golang.org/protobuf/encoding/protojson` to marshal/unmarshal the generated messages in handlers and the HTTP client.

Example `proto/contract.proto` (extend as needed):

```proto
syntax = "proto3";
package demo.v1;
option java_package = "com.demo.contract.v1";
option java_multiple_files = true;
option go_package = "github.com/you/demo/gen/demov1;demov1";

message CreateOrderRequest {
  string customer_id = 1;
  string sku = 2;
  int32 quantity = 3;
}
message OrderResponse {
  string order_id = 1;
  string status = 2;       // CONFIRMED | REJECTED
  double total_price = 3;
}

message ReserveStockRequest {
  string sku = 1;
  int32 quantity = 2;
}
message ReserveStockResponse {
  bool reserved = 1;
  int32 remaining = 2;
}

message CatalogItem {        // returned by A, consumed by B
  string sku = 1;
  string name = 2;
  int32 pack_size = 3;
}
```

Example `buf.gen.yaml`:

```yaml
version: v2
plugins:
  - remote: buf.build/protocolbuffers/java
    out: services/order-service/src/main/java
  - remote: buf.build/protocolbuffers/go
    out: services/inventory-service/gen
    opt: paths=source_relative
```

> **Documented alternative (the agent may choose this instead, but must then mirror every requirement):** OpenAPI 3.1 spec + `openapi-generator` to produce Spring server interfaces + models for A and Go client/models for B. OpenAPI is the more REST-idiomatic option; Protobuf is chosen here for the stronger, more compact cross-language codegen and gRPC-readiness.

---

## 2) REST API and the bidirectional call flow

Design the endpoints so that **a single inbound request to A produces a call chain that spans A → B → A** (this satisfies "A calls a service from B and B a service from A" *and* yields a multi-hop trace).

Illustrative flow (you may adjust the domain, but the **A → B → A invariant must hold**):

1. Client → **A** `POST /api/orders` with `CreateOrderRequest`.
2. **A** calls **B** `POST /api/inventory/reserve` with `ReserveStockRequest` (A → B).
3. To complete the reservation, **B** calls **A** `GET /api/orders/catalog/{sku}` returning `CatalogItem` (B → A).
4. Responses bubble back up; A returns `OrderResponse`.

Each service exposes its endpoints and acts as an HTTP client to the other (A uses Spring `RestClient`/`WebClient`; B uses `net/http` wrapped with `otelhttp`). Make the peer base URLs configurable via environment variables (e.g. `INVENTORY_BASE_URL`, `ORDER_BASE_URL`) and default them to the docker-compose service names.

---

## 3) OpenTelemetry / distributed tracing

**Propagation format:** **W3C Trace Context** (`traceparent` / `tracestate` headers) on both sides — this is the default for both stacks and is what makes the Java↔Go hops join into one trace. Do not use B3 unless you configure both sides for it.

**Service A (Spring Boot 3):**
- Use **Micrometer Tracing with the OpenTelemetry bridge** (`micrometer-tracing-bridge-otel`) + `opentelemetry-exporter-otlp`. This auto-instruments inbound server requests and outbound `RestClient`/`WebClient` calls and propagates `traceparent` automatically.
- Set the service name (`spring.application.name=order-service` or `OTEL_SERVICE_NAME`), `service.version`, and `deployment.environment` resource attributes. Set sampling to always-on for the demo.
- *(Zero-code alternative: attach the `opentelemetry-javaagent.jar` instead — note it in the README if you go that route.)*

**Service B (Go):**
- Use the **OpenTelemetry Go SDK** (`go.opentelemetry.io/otel`) with:
  - `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp` wrapping **both** the server handlers and the outbound HTTP client/transport (this propagates `traceparent` in and out).
  - An **OTLP exporter** (`otlptracegrpc` or `otlptracehttp`).
  - A `resource` with `service.name=inventory-service`, `service.version`, `deployment.environment`, and a configured `TracerProvider` + W3C `TextMapPropagator`.

**Export pipeline:** both services export **OTLP** to an **OpenTelemetry Collector**; the Collector exports to **Jaeger**. (Recent Jaeger ingests OTLP natively, so the Collector could be skipped by exporting straight to Jaeger — but include the Collector as the realistic default.)

---

## 4) Observability backend (`docker-compose.yml`)

Services to include:

- `order-service` (built from A's Dockerfile)
- `inventory-service` (built from B's Dockerfile)
- `otel-collector` (Collector contrib image, config mounted)
- `jaeger` (recent all-in-one with OTLP ingestion enabled; expose the Jaeger UI on `16686`)

Example `otel-collector-config.yaml`:

```yaml
receivers:
  otlp:
    protocols:
      grpc: { endpoint: 0.0.0.0:4317 }
      http: { endpoint: 0.0.0.0:4318 }
processors:
  batch: {}
exporters:
  otlp/jaeger:
    endpoint: jaeger:4317
    tls: { insecure: true }
service:
  pipelines:
    traces:
      receivers: [otlp]
      processors: [batch]
      exporters: [otlp/jaeger]
```

Point each service at the Collector via `OTEL_EXPORTER_OTLP_ENDPOINT` (e.g. `http://otel-collector:4318` for HTTP or `otel-collector:4317` for gRPC).

> **ELK alternative for the "or ELK" requirement:** to view traces in Kibana instead of/alongside Jaeger, add an Elasticsearch/Elastic-APM exporter to the Collector pipeline (or send OTLP to Elastic's APM/OTLP endpoint) and stand up Elasticsearch + Kibana. Document this as an optional path; keep Jaeger as the primary because it ingests OTLP directly with no extra mapping.

---

## 5) Suggested repository layout (monorepo)

```
.
├── proto/
│   ├── contract.proto
│   ├── buf.yaml
│   └── buf.gen.yaml
├── services/
│   ├── order-service/        # Java 21 / Spring Boot 3.x (Maven or Gradle)
│   │   ├── src/main/java/...  # app code + generated proto Java classes
│   │   ├── Dockerfile
│   │   └── pom.xml | build.gradle
│   └── inventory-service/     # Go 1.22+
│       ├── gen/               # generated *.pb.go
│       ├── cmd/ internal/ ...
│       ├── Dockerfile
│       └── go.mod
├── deploy/
│   ├── docker-compose.yml
│   └── otel-collector-config.yaml
├── Makefile                   # gen / build / up / smoke targets
└── README.md
```

Key Java dependencies: `spring-boot-starter-web`, `protobuf-java`, `protobuf-java-util`, `micrometer-tracing-bridge-otel`, `opentelemetry-exporter-otlp`, plus the Buf/protobuf build plugin if not generating via the Buf CLI.

Key Go modules: `go.opentelemetry.io/otel`, `.../sdk`, the OTLP trace exporter, `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp`, `google.golang.org/protobuf`.

---

## 6) Build, run, and verify

Provide a `Makefile` (and document in the README) with at least:

- `make gen` → run `buf generate` to produce Java + Go types.
- `make build` → build both service images.
- `make up` → `docker compose up --build`.
- `make smoke` → fire the test request below.

Verification steps the README must include:

```bash
# 1) generate types and start everything
make gen && make up

# 2) hit Service A (this triggers A -> B -> A under the hood)
curl -s -X POST http://localhost:8080/api/orders \
  -H 'Content-Type: application/json' \
  -d '{"customerId":"c-123","sku":"SKU-1","quantity":2}'

# 3) open Jaeger and confirm the trace
open http://localhost:16686   # select service "order-service", find the trace
```

In Jaeger the operation must appear as **one trace** containing spans from **both** `order-service` and `inventory-service`, with correct parent/child nesting and a shared `traceId`.

---

## 7) Acceptance criteria (Definition of Done)

- [ ] `proto/` is the **only** place message shapes are defined; `make gen` regenerates Java and Go types and both compile. No generated file is hand-edited.
- [ ] Service A (Spring Boot, Java 21) and Service B (Go) each expose REST endpoints and call the other's endpoint; the demo flow exercises **A → B → A**.
- [ ] Payloads on the wire are JSON using the canonical Protobuf-JSON mapping, deserialized into the generated types on each side.
- [ ] OpenTelemetry is active on both services using **W3C Trace Context**; `traceparent` is propagated on **both** REST hops.
- [ ] `docker compose up` starts A, B, the OTel Collector, and Jaeger.
- [ ] The `curl` request to A returns a valid `OrderResponse`, and the same operation shows in Jaeger as **a single trace with ≥3 spans across both services**, correct parent/child links, identical `traceId`.
- [ ] Services appear in Jaeger as `order-service` and `inventory-service`.
- [ ] `README.md` documents architecture, contract/codegen workflow, the tracing setup, the W3C-propagation choice, how to run, and how to find the trace; it also notes the OpenAPI and ELK alternatives.

## 8) Constraints & non-goals

- **REST only** for inter-service transport (no gRPC on the wire). Protobuf is used purely as the schema/IDL + JSON serialization.
- One single-source-of-truth schema; no duplicated hand-written DTOs.
- Idiomatic code and project structure on each side; keep business logic minimal — the point is the contract + tracing plumbing.
- No persistent database required (in-memory stubs are fine).

## 9) Stretch goals (optional)

- Emit OTel **metrics** and **structured logs** that carry `trace_id`/`span_id` (and ship logs to ELK so traces and logs correlate in Kibana — the natural "ELK" extension).
- Add health/readiness endpoints, request timeouts, and a couple of retries on the outbound calls (and confirm retries show as child spans).
- Add a `buf lint` + breaking-change check in CI.

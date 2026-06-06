# Two interoperating microservices with a shared contract + distributed tracing

A runnable demo of **two microservices that call each other over REST**, where:

1. The request/response DTOs **and the callable operations** on both sides are generated from
   **one language-neutral schema** (OpenAPI 3) — a single source of truth, so the services
   can't drift apart. Each service gets a strongly-typed **client** to call the other and a
   **server interface** to implement, with no hand-written HTTP plumbing — the cross-language
   equivalent of a Spring Cloud OpenFeign client.
2. **OpenTelemetry** is wired up on both sides; `traceId`/`spanId` propagate across the
   REST hops via **W3C Trace Context**, and the full cross-service call chain shows up as
   **one connected trace in Jaeger**.

| Service | Language / stack | Port | Base path |
| --- | --- | --- | --- |
| **order-service** (A) | Java 21, Spring Boot 3.4 | `8080` | `/api/orders` |
| **inventory-service** (B) | Go 1.24 | `8081` | `/api/inventory` |

## Architecture

```
                  POST /api/orders
   client ────────────────────────────▶ order-service (A, Java/Spring Boot)
                                              │   ▲
                 A → B: POST /reserve         │   │  B → A: GET /catalog/{sku}
                                              ▼   │
                                          inventory-service (B, Go)

   Both services export OTLP spans ─▶ otel-collector ─▶ jaeger (UI :16686)
```

### The A → B → A call chain

A single inbound request fans out into a multi-hop trace:

1. `client → A`  `POST /api/orders` with `CreateOrderRequest`.
2. `A → B`  `POST /api/inventory/reserve` with `ReserveStockRequest`.
3. `B → A`  `GET /api/orders/catalog/{sku}` returning `CatalogItem` (to resolve pack size / price).
4. `B` reserves whole packs of stock and returns `ReserveStockResponse`; `A` returns `OrderResponse`.

This satisfies the **A → B → A invariant** and yields a trace with spans from *both*
services under one `traceId`.

## The shared contract (single source of truth)

Defined once in [`contract/openapi.yaml`](contract/openapi.yaml) — **both the DTO schemas and
the operations** (the functions). The transport is plain REST/JSON; property names are
camelCase so it reads like a normal REST API while every type *and every client/server stub*
is generated, never hand-written.

Each operation is tagged with the service that **hosts** it (`orders` → Service A,
`inventory` → Service B); the other service consumes it through a generated client.

| Side | Generator | Generates | Tracked? |
| --- | --- | --- | --- |
| Go (B) | [`oapi-codegen`](https://github.com/oapi-codegen/oapi-codegen) | DTO structs, a **strict server interface** to implement, and a **typed client** for the B → A hop | yes — [`services/inventory-service/gen/`](services/inventory-service/gen) |
| Java (A) | [`openapi-generator`](https://openapi-generator.tech) (Maven, build time) | DTO POJOs and **Spring MVC API interfaces** (server + Feign client) | no — `target/generated-sources/` |

Both sides talk standard JSON (Jackson on Java, `encoding/json` on Go), so they stay
wire-compatible.

### Generated clients & server interfaces — "Feign for functions"

Putting the *operations* in the contract means the caller gets a typed client and the host
gets a typed server interface, for free:

**Java (Service A).** `openapi-generator` emits one Spring MVC interface per tag — `OrdersApi`
and `InventoryApi` — carrying the `@RequestMapping` annotations. The same `InventoryApi` is
used **both ways**:

- **Server:** `OrderController implements OrdersApi` inherits the mappings and only supplies
  behaviour ([`OrderController.java`](services/order-service/src/main/java/com/demo/order/web/OrderController.java)).
- **Client:** a one-line declarative Feign client *extends* the generated interface
  ([`InventoryClient.java`](services/order-service/src/main/java/com/demo/order/client/InventoryClient.java)):

  ```java
  @FeignClient(name = "inventory-service", url = "${inventory.base-url}")
  public interface InventoryClient extends InventoryApi {}
  ```

  That is the entire A → B client — no URL, verb, or (de)serialization is hand-written.

**Go (Service B).** `oapi-codegen` emits a strict, fully typed `StrictServerInterface`
(`ReserveStock` / `GetHealth` take and return typed objects; the generated wrapper handles
JSON and routing) which
[`inventory.Service`](services/inventory-service/internal/inventory/service.go) implements,
plus a typed `ClientWithResponses` it uses for the B → A catalog lookup.

### Regenerating

```bash
make gen          # oapi-codegen (Go).  Java regenerates automatically on every Maven build.
# Windows:
./scripts/tasks.ps1 gen
```

`make gen` runs `oapi-codegen` through `go run` (no separate install — just Go + network on
first use). The three [codegen configs](services/inventory-service/codegen) produce the shared
types, the server interface (`inventory` tag), and the client (`orders` tag). The Java APIs and
DTOs are produced by the `openapi-generator-maven-plugin` during the `generate-sources` phase,
so they are always in sync with the build (only Maven Central is needed for the Java image).

## Distributed tracing

**Propagation: W3C Trace Context** (`traceparent` / `tracestate` headers). It is the default
for both stacks, which is exactly what makes the Java ↔ Go hops join into a single trace —
no per-side configuration or B3 conversion needed. (Switching to B3 would require configuring
*both* sides explicitly, so W3C is the natural, lowest-friction choice.)

**Service A (Spring Boot):** Micrometer Tracing with the **OpenTelemetry bridge**
(`micrometer-tracing-bridge-otel`) + `opentelemetry-exporter-otlp`. Inbound server requests
and outbound **Feign** client calls (via `feign-micrometer`) are auto-instrumented;
`traceparent` is injected/extracted automatically. Resource attributes (`service.name` from
`spring.application.name`, `service.version`, `deployment.environment`) and always-on sampling
are set in [`application.yaml`](services/order-service/src/main/resources/application.yaml).
*(Zero-code alternative: attach `opentelemetry-javaagent.jar` instead of the bridge.)*

**Service B (Go):** the OpenTelemetry Go SDK with
`contrib/instrumentation/net/http/otelhttp` wrapping **both** the generated server mux and the
outbound HTTP transport (so `traceparent` flows in and out), an OTLP/HTTP exporter, a
`resource`, an always-on sampler, and a W3C `TextMapPropagator`. See
[`internal/tracing/tracing.go`](services/inventory-service/internal/tracing/tracing.go).

**Export pipeline:** both services export **OTLP** to an **OpenTelemetry Collector**
([`deploy/otel-collector-config.yaml`](deploy/otel-collector-config.yaml)), which forwards to
**Jaeger**. (Recent Jaeger ingests OTLP natively, so the Collector could be skipped — it's
included as the realistic default.)

## Run it

Requires Docker + Docker Compose v2.

```bash
# from the repo root
docker compose -f deploy/docker-compose.yml up --build
# or:  make up
# Windows:  ./scripts/tasks.ps1 up
```

This builds and starts `order-service`, `inventory-service`, `otel-collector`, and `jaeger`.

### Verify

```bash
# Fire a request at Service A (triggers A -> B -> A under the hood):
curl -s -X POST http://localhost:8080/api/orders \
  -H 'Content-Type: application/json' \
  -d '{"customerId":"c-123","sku":"SKU-1","quantity":2}'
# -> {"orderId":"...","status":"CONFIRMED","totalPrice":19.98}
```

PowerShell:

```powershell
./scripts/tasks.ps1 smoke
# or:
Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/orders `
  -ContentType 'application/json' -Body '{"customerId":"c-123","sku":"SKU-1","quantity":2}'
```

Then open Jaeger and find the trace:

```
http://localhost:16686    # Service = "order-service", click Find Traces
```

You should see **one trace with ≥3 spans across both services** — e.g.
`POST /api/orders` (order-service) → client call → `POST /api/inventory/reserve`
(inventory-service) → client call → `GET /api/orders/catalog/{sku}` (order-service) — with
correct parent/child nesting and an identical `traceId`. Both `order-service` and
`inventory-service` appear in the Jaeger service list.

### Endpoints

| Method | URL | Service | Purpose |
| --- | --- | --- | --- |
| `POST` | `/api/orders` | A | Place an order (entry point). |
| `GET` | `/api/orders/catalog/{sku}` | A | Catalog lookup (called by B). |
| `POST` | `/api/inventory/reserve` | B | Reserve stock (called by A). |
| `GET` | `/api/inventory/health` | B | Liveness. |
| `GET` | `/actuator/health` | A | Liveness. |

Seeded SKUs: `SKU-1` (pack 2, $9.99, stock 100), `SKU-2` (pack 5, $19.50, stock 40),
`SKU-3` (pack 1, $4.25, stock 0 → reservation rejected).

## Repository layout

```
contract/openapi.yaml          shared contract (single source of truth: DTOs + operations)
services/
  order-service/               Java 21 / Spring Boot 3.4 (Service A); APIs generated by Maven
  inventory-service/           Go 1.24 (Service B)
    codegen/                   oapi-codegen configs (types / server / client)
    gen/                       generated Go (tracked): types, strict server, client
deploy/
  docker-compose.yml  otel-collector-config.yaml
scripts/tasks.ps1              Windows helper (Makefile equivalent)
Makefile                       gen / build / up / down / smoke / clean
```

## Documented alternatives

- **Contract IDL → Protobuf / gRPC.** Instead of OpenAPI, the operations could be declared as
  gRPC `service` blocks in a `.proto` and compiled to client stubs + server skeletons. That
  trades REST/JSON for binary HTTP/2 — use **Connect** (`connectrpc`) to keep JSON over
  HTTP/1.1. OpenAPI is used here because it is the most REST-idiomatic way to keep the existing
  JSON API while generating the *functions*, not just the DTOs.
- **Trace backend → ELK / Kibana.** To view traces (and correlated logs) in Kibana, add an
  Elasticsearch/Elastic-APM exporter to the Collector pipeline (or send OTLP to Elastic's
  OTLP endpoint) and stand up Elasticsearch + Kibana. Jaeger is kept as the primary because
  it ingests OTLP directly with no extra mapping. The Spring logs already carry
  `traceId`/`spanId` (see the logging pattern in `application.yaml`), which is what makes
  trace↔log correlation in Kibana work.

## Pinned versions

Java 21 (LTS) · Spring Boot 3.4.2 · Spring Cloud 2024.0.1 · openapi-generator 7.22.0 ·
Go 1.24 · oapi-codegen 2.4.1 · OpenTelemetry Go SDK 1.33 / otelhttp 0.58 · OpenTelemetry
Collector (contrib) 0.116.0 · Jaeger all-in-one 1.62.

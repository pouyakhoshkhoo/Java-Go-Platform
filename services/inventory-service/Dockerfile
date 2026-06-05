# syntax=docker/dockerfile:1

# --- build stage -------------------------------------------------------------
FROM golang:1.24 AS build
# Use the bundled toolchain only (the pinned deps target <= 1.24).
ENV GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/inventory-service ./cmd/server

# --- runtime stage -----------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/inventory-service /inventory-service
EXPOSE 8081
USER nonroot:nonroot
ENTRYPOINT ["/inventory-service"]

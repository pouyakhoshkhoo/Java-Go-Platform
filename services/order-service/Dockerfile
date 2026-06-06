# syntax=docker/dockerfile:1

# --- build stage: generate Java APIs + DTOs from OpenAPI + package fat jar ----
# Build context is the repo root (see deploy/docker-compose.yml) so the shared
# contract/ directory is available at the same ../../contract relative path the
# pom expects.
FROM maven:3.9-eclipse-temurin-21 AS build
WORKDIR /workspace
COPY contract ./contract
COPY services/order-service ./services/order-service
WORKDIR /workspace/services/order-service
RUN mvn -B -ntp clean package -DskipTests

# --- runtime stage -----------------------------------------------------------
FROM eclipse-temurin:21-jre
WORKDIR /app
COPY --from=build /workspace/services/order-service/target/app.jar app.jar
EXPOSE 8080
ENTRYPOINT ["java", "-jar", "app.jar"]

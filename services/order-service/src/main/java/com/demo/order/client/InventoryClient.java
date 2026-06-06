package com.demo.order.client;

import org.springframework.cloud.openfeign.FeignClient;

import com.demo.api.InventoryApi;

/**
 * Declarative client for the A -> B hop (order-service calling inventory-service).
 *
 * <p>This is the cross-language "Feign for functions" piece: the callable
 * operations are declared once in the OpenAPI contract and generated into the
 * {@link InventoryApi} interface (carrying the Spring MVC mapping annotations).
 * Turning that interface into a working REST client is a single declaration —
 * no HTTP method, path, or (de)serialization is hand-written here. The same
 * generated {@code InventoryApi} is implemented as a server interface by
 * inventory-service.
 *
 * <p>Spring Cloud OpenFeign builds the implementation at runtime; with
 * {@code feign-micrometer} on the classpath it is observation-instrumented, so
 * the outbound call gets a client span and the W3C {@code traceparent} header.
 */
@FeignClient(name = "inventory-service", url = "${inventory.base-url}")
public interface InventoryClient extends InventoryApi {
}

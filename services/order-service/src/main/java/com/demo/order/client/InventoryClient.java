package com.demo.order.client;

import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.MediaType;
import org.springframework.stereotype.Component;
import org.springframework.web.client.RestClient;

import com.demo.contract.v1.ReserveStockRequest;
import com.demo.contract.v1.ReserveStockResponse;
import com.demo.order.config.ProtobufJson;

/**
 * HTTP client for the A -> B hop (order-service calling inventory-service).
 *
 * <p>The {@link RestClient} is built from the auto-configured builder, which
 * carries Micrometer's observation instrumentation; that is what creates the
 * client span and injects the W3C {@code traceparent} header on the outbound
 * request. The Protobuf-JSON converter is added at the front so the generated
 * message types are serialized as canonical Protobuf-JSON.
 */
@Component
public class InventoryClient {

    private final RestClient restClient;

    public InventoryClient(RestClient.Builder builder,
                           @Value("${inventory.base-url}") String baseUrl) {
        this.restClient = builder
                .baseUrl(baseUrl)
                .messageConverters(converters -> converters.add(0, ProtobufJson.converter()))
                .build();
    }

    public ReserveStockResponse reserve(String sku, int quantity) {
        ReserveStockRequest request = ReserveStockRequest.newBuilder()
                .setSku(sku)
                .setQuantity(quantity)
                .build();

        return restClient.post()
                .uri("/api/inventory/reserve")
                .contentType(MediaType.APPLICATION_JSON)
                .accept(MediaType.APPLICATION_JSON)
                .body(request)
                .retrieve()
                .body(ReserveStockResponse.class);
    }
}

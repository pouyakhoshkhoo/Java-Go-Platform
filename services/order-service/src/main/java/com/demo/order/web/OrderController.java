package com.demo.order.web;

import java.util.UUID;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.http.MediaType;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

import com.demo.contract.v1.CatalogItem;
import com.demo.contract.v1.CreateOrderRequest;
import com.demo.contract.v1.OrderResponse;
import com.demo.contract.v1.ReserveStockResponse;
import com.demo.order.catalog.CatalogService;
import com.demo.order.client.InventoryClient;

/**
 * REST endpoints for Service A.
 *
 * <p>{@code POST /api/orders} drives the A -> B -> A call chain: it calls
 * inventory-service to reserve stock (A -> B), and inventory-service calls
 * back into {@code GET /api/orders/catalog/{sku}} (B -> A) to resolve the
 * catalog item. The whole chain shows up as one trace in Jaeger.
 */
@RestController
@RequestMapping("/api/orders")
public class OrderController {

    private static final Logger log = LoggerFactory.getLogger(OrderController.class);

    private final InventoryClient inventoryClient;
    private final CatalogService catalog;

    public OrderController(InventoryClient inventoryClient, CatalogService catalog) {
        this.inventoryClient = inventoryClient;
        this.catalog = catalog;
    }

    @PostMapping(consumes = MediaType.APPLICATION_JSON_VALUE, produces = MediaType.APPLICATION_JSON_VALUE)
    public OrderResponse createOrder(@RequestBody CreateOrderRequest request) {
        log.info("Creating order: customer={} sku={} qty={}",
                request.getCustomerId(), request.getSku(), request.getQuantity());

        // A -> B : reserve stock (B will call back into A for the catalog).
        ReserveStockResponse reservation =
                inventoryClient.reserve(request.getSku(), request.getQuantity());

        CatalogItem item = catalog.get(request.getSku());
        boolean confirmed = reservation.getReserved();
        double totalPrice = confirmed ? item.getUnitPrice() * request.getQuantity() : 0.0;

        OrderResponse response = OrderResponse.newBuilder()
                .setOrderId(UUID.randomUUID().toString())
                .setStatus(confirmed ? "CONFIRMED" : "REJECTED")
                .setTotalPrice(totalPrice)
                .build();

        log.info("Order {} -> {} (remaining stock={})",
                response.getOrderId(), response.getStatus(), reservation.getRemaining());
        return response;
    }

    // B -> A : catalog lookup invoked by inventory-service while reserving.
    @GetMapping(value = "/catalog/{sku}", produces = MediaType.APPLICATION_JSON_VALUE)
    public CatalogItem catalog(@PathVariable String sku) {
        log.info("Catalog lookup (called by inventory-service): sku={}", sku);
        return catalog.get(sku);
    }
}

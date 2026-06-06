package com.demo.order.web;

import java.util.UUID;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.web.bind.annotation.RestController;

import com.demo.api.OrdersApi;
import com.demo.contract.v1.CatalogItem;
import com.demo.contract.v1.CreateOrderRequest;
import com.demo.contract.v1.OrderResponse;
import com.demo.contract.v1.ReserveStockRequest;
import com.demo.contract.v1.ReserveStockResponse;
import com.demo.order.catalog.CatalogService;
import com.demo.order.client.InventoryClient;

/**
 * REST endpoints for Service A.
 *
 * <p>The HTTP mappings (paths, verbs, request/response binding) are inherited
 * from the generated {@link OrdersApi} interface, so this class only supplies
 * the behaviour. {@code POST /api/orders} drives the A -> B -> A call chain: it
 * calls inventory-service to reserve stock (A -> B), and inventory-service calls
 * back into {@code GET /api/orders/catalog/{sku}} (B -> A) to resolve the
 * catalog item. The whole chain shows up as one trace in Jaeger.
 */
@RestController
public class OrderController implements OrdersApi {

    private static final Logger log = LoggerFactory.getLogger(OrderController.class);

    private final InventoryClient inventoryClient;
    private final CatalogService catalog;

    public OrderController(InventoryClient inventoryClient, CatalogService catalog) {
        this.inventoryClient = inventoryClient;
        this.catalog = catalog;
    }

    @Override
    public OrderResponse createOrder(CreateOrderRequest request) {
        log.info("Creating order: customer={} sku={} qty={}",
                request.getCustomerId(), request.getSku(), request.getQuantity());

        // A -> B : reserve stock (B will call back into A for the catalog).
        ReserveStockResponse reservation = inventoryClient.reserveStock(
                new ReserveStockRequest().sku(request.getSku()).quantity(request.getQuantity()));

        CatalogItem item = catalog.get(request.getSku());
        boolean confirmed = Boolean.TRUE.equals(reservation.getReserved());
        double totalPrice = confirmed ? item.getUnitPrice() * request.getQuantity() : 0.0;

        OrderResponse response = new OrderResponse()
                .orderId(UUID.randomUUID().toString())
                .status(confirmed ? "CONFIRMED" : "REJECTED")
                .totalPrice(totalPrice);

        log.info("Order {} -> {} (remaining stock={})",
                response.getOrderId(), response.getStatus(), reservation.getRemaining());
        return response;
    }

    // B -> A : catalog lookup invoked by inventory-service while reserving.
    @Override
    public CatalogItem getCatalogItem(String sku) {
        log.info("Catalog lookup (called by inventory-service): sku={}", sku);
        return catalog.get(sku);
    }
}

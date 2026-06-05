package com.demo.order.catalog;

import java.util.Map;

import org.springframework.stereotype.Service;

import com.demo.contract.v1.CatalogItem;

/** In-memory product catalog owned by Service A. */
@Service
public class CatalogService {

    private final Map<String, CatalogItem> items = Map.of(
            "SKU-1", item("SKU-1", "Widget", 2, 9.99),
            "SKU-2", item("SKU-2", "Gadget", 5, 19.50),
            "SKU-3", item("SKU-3", "Gizmo", 1, 4.25));

    public CatalogItem get(String sku) {
        return items.getOrDefault(sku, item(sku, "Unknown", 1, 0.0));
    }

    private static CatalogItem item(String sku, String name, int packSize, double unitPrice) {
        return CatalogItem.newBuilder()
                .setSku(sku)
                .setName(name)
                .setPackSize(packSize)
                .setUnitPrice(unitPrice)
                .build();
    }
}

package com.demo.order.config;

import com.google.protobuf.util.JsonFormat;
import org.springframework.http.converter.protobuf.ProtobufJsonFormatHttpMessageConverter;

/**
 * Factory for the converter that maps generated Protobuf messages to/from the
 * canonical Protobuf-JSON wire format. Used on both the inbound (Spring MVC)
 * and outbound ({@code RestClient}) sides so the contract types travel as JSON.
 */
public final class ProtobufJson {

    private ProtobufJson() {
    }

    public static ProtobufJsonFormatHttpMessageConverter converter() {
        return new ProtobufJsonFormatHttpMessageConverter(
                JsonFormat.parser().ignoringUnknownFields(),
                JsonFormat.printer());
    }
}

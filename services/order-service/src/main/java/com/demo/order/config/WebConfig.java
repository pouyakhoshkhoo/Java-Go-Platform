package com.demo.order.config;

import java.util.List;

import org.springframework.context.annotation.Configuration;
import org.springframework.http.converter.HttpMessageConverter;
import org.springframework.web.servlet.config.annotation.WebMvcConfigurer;

/**
 * Registers the Protobuf-JSON converter at the front of the Spring MVC
 * converter list so generated message types are (de)serialized as canonical
 * Protobuf-JSON before Jackson gets a chance to handle them.
 */
@Configuration
public class WebConfig implements WebMvcConfigurer {

    @Override
    public void extendMessageConverters(List<HttpMessageConverter<?>> converters) {
        converters.add(0, ProtobufJson.converter());
    }
}

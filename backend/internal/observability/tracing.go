package observability

import (
	"context"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
)

// InitTracing initializes OpenTelemetry with W3C TraceContext propagation.
// When collectorEndpoint is empty, it still installs an in-process SDK TracerProvider
// (without a network exporter) so Trace IDs are generated and propagated across
// Go API -> PostgreSQL -> RabbitMQ -> Rust workers even without a collector running.
func InitTracing(ctx context.Context, serviceName, collectorEndpoint string, sampleRatio float64) (func(context.Context) error, error) {
	if sampleRatio <= 0 || sampleRatio > 1 {
		sampleRatio = 1.0
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(serviceName),
			semconv.ServiceVersion("0.5.0"),
		),
	)
	if err != nil {
		return nil, err
	}

	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(sampleRatio))),
	}

	if ep := strings.TrimSpace(collectorEndpoint); ep != "" {
		ep = strings.TrimPrefix(ep, "http://")
		ep = strings.TrimPrefix(ep, "https://")
		exp, expErr := otlptracehttp.New(ctx,
			otlptracehttp.WithEndpoint(ep),
			otlptracehttp.WithInsecure(),
			otlptracehttp.WithTimeout(3*time.Second),
		)
		if expErr == nil {
			opts = append(opts, sdktrace.WithBatcher(exp))
		}
	}

	tp := sdktrace.NewTracerProvider(opts...)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	return tp.Shutdown, nil
}

// Tracer returns the named EventForge OpenTelemetry tracer.
func Tracer(name string) trace.Tracer {
	return otel.Tracer(name)
}

// TraceIDFromContext extracts the hex W3C trace ID if a valid span exists.
func TraceIDFromContext(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

// InjectTraceParent serializes the current span context into a W3C traceparent string.
func InjectTraceParent(ctx context.Context) string {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return carrier["traceparent"]
}

// ExtractTraceParent restores a parent span context from a W3C traceparent header.
func ExtractTraceParent(ctx context.Context, traceParent string) context.Context {
	if strings.TrimSpace(traceParent) == "" {
		return ctx
	}
	carrier := propagation.MapCarrier{"traceparent": traceParent}
	return otel.GetTextMapPropagator().Extract(ctx, carrier)
}

// HTTPTracingMiddleware creates a root/child span per HTTP request and echoes X-Trace-ID.
func HTTPTracingMiddleware(serviceName string) func(http.Handler) http.Handler {
	tr := otel.Tracer(serviceName)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
			ctx, span := tr.Start(ctx, r.Method+" "+r.URL.Path)
			defer span.End()

			if tid := TraceIDFromContext(ctx); tid != "" {
				w.Header().Set("X-Trace-ID", tid)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

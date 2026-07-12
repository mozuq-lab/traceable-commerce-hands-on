// OpenTelemetry bootstrap — import this module FIRST (see index.ts) so the
// http/undici instrumentations can patch the runtime before anything uses it.
// Mirrors the Go services: OTLP to the collector, W3C propagation (the SDK
// default), and telemetry failures never break the business.
import { NodeSDK } from "@opentelemetry/sdk-node";
import { OTLPTraceExporter } from "@opentelemetry/exporter-trace-otlp-http";
import { HttpInstrumentation } from "@opentelemetry/instrumentation-http";
import { UndiciInstrumentation } from "@opentelemetry/instrumentation-undici";
import { resourceFromAttributes } from "@opentelemetry/resources";

// The Go services read OTEL_EXPORTER_OTLP_ENDPOINT as a gRPC (:4317)
// endpoint; this service uses OTLP/HTTP, so it has its own variable.
const endpoint =
  process.env.ASSISTANT_OTLP_HTTP_ENDPOINT ?? "http://localhost:4318";

const sdk = new NodeSDK({
  resource: resourceFromAttributes({
    "service.name": "commerce-assistant",
    "service.namespace": "traceable-commerce",
    "service.version": process.env.APP_VERSION ?? "dev",
    "deployment.environment.name": process.env.APP_ENV ?? "local",
  }),
  traceExporter: new OTLPTraceExporter({ url: `${endpoint}/v1/traces` }),
  instrumentations: [new HttpInstrumentation(), new UndiciInstrumentation()],
});

sdk.start();

export async function shutdownTelemetry(): Promise<void> {
  try {
    await sdk.shutdown();
  } catch (err) {
    console.error(JSON.stringify({ level: "WARN", msg: "telemetry flush failed", error: String(err) }));
  }
}

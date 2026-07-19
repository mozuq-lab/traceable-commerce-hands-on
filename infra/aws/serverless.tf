# x2 exercise: SQS + Lambda consumer + event source mapping, the serverless
# half of the async-trace story (docs/labs/x1-async-sqs.md is the local/
# ElasticMQ + long-poll worker half). Every resource here is guarded by
# var.enable_serverless (default false) so a disabled plan is a no-op for
# existing M14 users — see variables.tf for the flag and iam.tf for the two
# IAM changes this feature also needs (the api task role's new SQS actions,
# the Lambda execution role).
locals {
  # Both services/api/cmd/api/main.go (ORDER_EVENTS_QUEUE) and
  # services/worker/cmd/lambda/main.go (WORKER_QUEUE) already default to this
  # exact name when their env var is unset; naming it once here and wiring
  # it explicitly everywhere below means the Terraform-managed queue name
  # can never drift from what either binary expects.
  order_events_queue_name = "order-created"

  lambda_function_name = "${var.project}-order-events-consumer"

  # Env for the Lambda consumer. Mirrors ecs.tf's local.common_env style
  # (explicit values a learner can read here without opening Go source) in
  # the map shape aws_lambda_function.environment wants, plus the one
  # business var the handler needs.
  #
  # OTEL_EXPORTER_OTLP_ENDPOINT: services/worker/internal/observability
  # already defaults to localhost:4317 when this is unset, which is also
  # where the ADOT Lambda extension's local collector listens — set
  # explicitly anyway, matching ecs.tf's common_env, so the wiring is
  # visible here rather than only in Go source.
  lambda_env = {
    APP_ENV                     = "aws"
    APP_VERSION                 = var.image_tag
    OTEL_EXPORTER_OTLP_ENDPOINT = "http://localhost:4317"
    WORKER_QUEUE                = local.order_events_queue_name
  }

  # Appended to the api container's environment (ecs.tf) only when the
  # exercise is enabled; concat() with this empty when disabled keeps that
  # resource's rendering identical to today. ORDER_EVENTS_SQS_ENDPOINT is
  # deliberately never set here: left unset, services/api/cmd/api/main.go
  # takes the real-AWS path (bare LoadDefaultConfig: task-role credentials,
  # ECS-injected region, no BaseEndpoint) — verified against main.go's
  # dual-path construction introduced alongside this file.
  order_events_env = var.enable_serverless ? [
    { name = "ORDER_EVENTS_MODE", value = "sqs" },
    { name = "ORDER_EVENTS_QUEUE", value = local.order_events_queue_name },
  ] : []
}

# Default attributes only, deliberately — but NOT because this resource's
# rendered attributes match a bare CreateQueue request "byte for byte" (they
# don't: the Terraform AWS provider always sends its own schema defaults for
# every attribute on every CreateQueue call it makes, e.g. max_message_size
# defaults to 262144 bytes/256KiB in this provider's schema, whereas a bare
# AWS API CreateQueue request with NO Attributes field defaults that same
# setting to 1MiB on the service side — two different "default" attribute
# sets that do not match each other).
#
# The real invariant this relies on is narrower, and is about the OTHER
# side of the idempotency check: services/api/internal/eventsqs.New's own
# CreateQueueInput sets no Attributes at all (see
# services/api/internal/eventsqs/publisher.go). Per AWS's CreateQueue
# documentation, QueueNameExists is raised only when the attributes carried
# by the INCOMING request differ from the existing queue's — an incoming
# request that specifies zero attributes has nothing to compare and
# therefore can never trigger that conflict, regardless of what this
# Terraform resource's own (non-default-to-AWS, but self-consistent)
# attributes happen to be. So the api's startup CreateQueue call succeeds
# against this Terraform-managed queue not because the two attribute sets
# are identical, but because the api's request never asserts one to compare.
resource "aws_sqs_queue" "order_events" {
  count = var.enable_serverless ? 1 : 0
  name  = local.order_events_queue_name
}

resource "aws_cloudwatch_log_group" "lambda_order_events" {
  count = var.enable_serverless ? 1 : 0
  # Lambda's own logging convention, distinct from data.tf's "/ecs/..."
  # group naming — this name must match the function name exactly for
  # Lambda to write into (and this retention policy to apply to) the same
  # group the console shows for it.
  name              = "/aws/lambda/${local.lambda_function_name}"
  retention_in_days = 7
}

resource "aws_lambda_function" "order_events_consumer" {
  count = var.enable_serverless ? 1 : 0

  function_name = local.lambda_function_name
  role          = aws_iam_role.lambda_execution[0].arn

  # provided.al2023 is a custom runtime: it always execs ./bootstrap from
  # the deployment package regardless of this value, but the resource
  # schema still requires a handler string, so this is documentation, not
  # behavior.
  handler       = "bootstrap"
  runtime       = "provided.al2023"
  architectures = ["arm64"]

  # `make lambda-build` (see Makefile) produces exactly this path, relative
  # to infra/aws — Terraform's working directory when run through make tf-*
  # (see the TF/TF_TTY docker invocations); path.module makes both
  # references below resilient to that assumption instead of quietly
  # depending on it.
  #
  # CRITICAL: filebase64sha256() is a plain function call in an argument,
  # not something gated by this resource's own count — Terraform's
  # validate walk evaluates every argument expression that doesn't depend
  # on count.index regardless of the count value that resolves for this
  # resource (confirmed empirically: deleting the zip and re-running `make
  # tf-validate` used to fail right here with "no such file or directory"
  # even with enable_serverless left at its default `false`, i.e. with this
  # resource's count evaluating to 0). That meant `terraform validate`
  # (and `plan`) hard-failed on any checkout that hadn't yet run `make
  # lambda-build` — every fresh M14 checkout with this exercise's flag
  # off, which directly contradicted this file's header comment promising
  # a no-op disabled state. The fileexists() guard below makes
  # source_code_hash null instead of calling filebase64sha256() at all
  # when the (gitignored) zip is absent; the lifecycle precondition
  # further down is now the sole real guard against a missing zip when the
  # exercise is actually enabled, enforced at plan/apply time.
  filename         = "${path.module}/dist/lambda-consumer.zip"
  source_code_hash = fileexists("${path.module}/dist/lambda-consumer.zip") ? filebase64sha256("${path.module}/dist/lambda-consumer.zip") : null

  layers = [var.adot_lambda_layer_arn]

  environment {
    variables = local.lambda_env
  }

  # Headroom for the ADOT extension process running alongside the handler
  # in the same execution environment, plus the ForceFlush call
  # lambdahandler.Handle makes before returning (bounded by
  # observability.FlushTimeout = 5s) — 128MB/3s (the platform defaults)
  # leave too little of either for comfort in this exercise. timeout = 15
  # is deliberately half of aws_sqs_queue.order_events's default (untouched
  # above) 30s visibility timeout: that keeps a full 2x headroom between a
  # stuck invocation timing out and the message becoming visible again for
  # redelivery, without having to also tune the queue's own
  # visibility_timeout_seconds attribute.
  memory_size = 256
  timeout     = 15

  depends_on = [aws_cloudwatch_log_group.lambda_order_events]

  # NOTE on verification: `terraform validate` does not evaluate
  # precondition/postcondition blocks at all (confirmed empirically —
  # HashiCorp's docs place custom-condition checking in the plan/apply
  # graph walk, which validate does not perform); both preconditions below
  # were exercised instead via `terraform console`, which DOES evaluate
  # variable validation and let us hand-check these condition expressions
  # against enable_serverless=true + an empty layer ARN / a missing zip.
  # They still matter for real `plan`/`apply` runs (the learner-run x2
  # exercise), which is where AWS actually enforces them.
  lifecycle {
    precondition {
      # Preconditions must reference something else in the configuration
      # (a bare fileexists(...) literal is rejected at validate time — this
      # ternary exists to satisfy that rule, not for its false branch: count
      # already guarantees var.enable_serverless is true whenever this
      # resource is expanded at all). This is now the ONLY guard for a
      # missing zip when the exercise is enabled: source_code_hash above no
      # longer calls filebase64sha256() unconditionally (see that comment),
      # so a missing dist/lambda-consumer.zip no longer surfaces as a
      # validate-time crash either way. This precondition is what turns a
      # missing zip into a clear, dedicated error at plan/apply time —
      # instead of an opaque provider-level failure once AWS actually tries
      # to read the (stale or absent) package during apply.
      condition     = var.enable_serverless ? fileexists("${path.module}/dist/lambda-consumer.zip") : true
      error_message = "infra/aws/dist/lambda-consumer.zip is missing — run `make lambda-build` first (see services/worker/cmd/lambda)."
    }

    # Mirrors variables.tf's adot_lambda_layer_arn validation block (belt
    # and suspenders): that block is the primary, earlier-firing guard at
    # plan/apply time; this one guards the same requirement at the point
    # this specific resource is built.
    precondition {
      condition     = var.adot_lambda_layer_arn != ""
      error_message = "adot_lambda_layer_arn must be set (the ADOT Lambda extension layer ARN for your region/arch) when enable_serverless is true."
    }
  }
}

# Small batch size: keeps a single invocation's worth of spans/log lines
# easy to read while walking the x2 exercise, at the cost of more (cheaper,
# per-invocation-billed) Lambda invocations under load — a lab-appropriate
# trade the same way DefaultTimeout constants elsewhere favor clarity over
# throughput.
resource "aws_lambda_event_source_mapping" "order_events" {
  count            = var.enable_serverless ? 1 : 0
  event_source_arn = aws_sqs_queue.order_events[0].arn
  function_name    = aws_lambda_function.order_events_consumer[0].arn
  batch_size       = 5
}

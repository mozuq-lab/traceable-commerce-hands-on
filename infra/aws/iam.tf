data "aws_iam_policy_document" "ecs_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

# Execution role: what ECS itself needs to start the task (pull images,
# write container logs, read the DATABASE_URL secret).
resource "aws_iam_role" "execution" {
  name               = "${var.project}-execution"
  assume_role_policy = data.aws_iam_policy_document.ecs_assume.json
}

resource "aws_iam_role_policy_attachment" "execution_managed" {
  role       = aws_iam_role.execution.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

data "aws_iam_policy_document" "execution_secrets" {
  statement {
    actions   = ["ssm:GetParameters"]
    resources = [aws_ssm_parameter.database_url.arn]
  }
}

resource "aws_iam_role_policy" "execution_secrets" {
  name   = "read-database-url"
  role   = aws_iam_role.execution.id
  policy = data.aws_iam_policy_document.execution_secrets.json
}

# Task role: what the running containers need. Only the ADOT sidecar uses
# it — the application keeps speaking plain OTLP to localhost and needs no
# AWS permissions at all (that separation is the M14 lesson).
resource "aws_iam_role" "task" {
  name               = "${var.project}-task"
  assume_role_policy = data.aws_iam_policy_document.ecs_assume.json
}

data "aws_iam_policy_document" "telemetry" {
  statement {
    sid = "XRayExport"
    actions = [
      "xray:PutTraceSegments",
      "xray:PutTelemetryRecords",
      "xray:GetSamplingRules",
      "xray:GetSamplingTargets",
    ]
    resources = ["*"]
  }

  statement {
    sid = "EMFMetricsViaLogs"
    actions = [
      "logs:CreateLogGroup",
      "logs:CreateLogStream",
      "logs:PutLogEvents",
      "logs:DescribeLogGroups",
      "logs:DescribeLogStreams",
      "logs:PutRetentionPolicy",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_role_policy" "telemetry" {
  name   = "adot-telemetry"
  role   = aws_iam_role.task.id
  policy = data.aws_iam_policy_document.telemetry.json
}

# x2 exercise (var.enable_serverless): the api container's own
# eventsqs.Publisher needs to create/find and send to the order-created
# queue — a business-action permission on the app itself, unlike the
# telemetry policy above which exists purely for the ADOT sidecar. Note the
# task role is shared across all three ECS services (api/inventory/
# assistant, see ecs.tf), so this also reaches inventory/assistant's
# containers even though only api calls SQS today — the same
# already-accepted lab tradeoff the telemetry policy above makes (one
# shared task role, not a per-service split); scoping the *actions* to
# exactly what the publisher calls, and the *resource* to this one queue,
# keeps the blast radius small regardless.
data "aws_iam_policy_document" "order_events_publish" {
  count = var.enable_serverless ? 1 : 0

  statement {
    sid = "PublishOrderEvents"
    actions = [
      "sqs:CreateQueue",
      "sqs:SendMessage",
      "sqs:GetQueueUrl",
    ]
    resources = [aws_sqs_queue.order_events[0].arn]
  }
}

resource "aws_iam_role_policy" "order_events_publish" {
  count  = var.enable_serverless ? 1 : 0
  name   = "order-events-publish"
  role   = aws_iam_role.task.id
  policy = data.aws_iam_policy_document.order_events_publish[0].json
}

# Lambda execution role for the x2 exercise's order-events consumer.
#
# ECS-vs-Lambda IAM contrast (the teaching point this exercise makes): ECS
# splits an execution role (what ECS itself needs — pull images, write
# container logs, above) from a task role (what the running containers
# need — telemetry, above). Lambda has no such split: the function's single
# role is assumed by the runtime AND by every layer/extension running
# inside the same execution environment, including the ADOT extension. There
# is no separate "orchestration" identity to keep telemetry permissions off
# of — the X-Ray write actions below have to live on the exact same role
# that also consumes the queue, because on Lambda that's the only role
# there is.
data "aws_iam_policy_document" "lambda_assume" {
  count = var.enable_serverless ? 1 : 0

  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "lambda_execution" {
  count              = var.enable_serverless ? 1 : 0
  name               = "${var.project}-order-events-lambda"
  assume_role_policy = data.aws_iam_policy_document.lambda_assume[0].json
}

data "aws_iam_policy_document" "lambda_execution" {
  count = var.enable_serverless ? 1 : 0

  # Consume-only on this one queue: the event source mapping's poll loop
  # needs Receive/Delete plus GetQueueAttributes (it reads queue attributes
  # to size its own polling), nothing else.
  statement {
    sid = "ConsumeOrderEvents"
    actions = [
      "sqs:ReceiveMessage",
      "sqs:DeleteMessage",
      "sqs:GetQueueAttributes",
    ]
    resources = [aws_sqs_queue.order_events[0].arn]
  }

  statement {
    sid = "LambdaLogs"
    actions = [
      "logs:CreateLogGroup",
      "logs:CreateLogStream",
      "logs:PutLogEvents",
    ]
    resources = ["${aws_cloudwatch_log_group.lambda_order_events[0].arn}:*"]
  }

  # Same enumerated X-Ray write actions as the ECS task role's telemetry
  # policy above (data.aws_iam_policy_document.telemetry) — assumption to
  # verify while writing the x2 doc: the ADOT Lambda extension's default
  # (unconfigured) pipeline is assumed to export traces to X-Ray the same
  # way the ECS sidecar's adot-config.yaml does, and NOT to also emit EMF
  # metrics via logs (services/worker never records custom metrics, so no
  # "DescribeLogGroups"/"PutRetentionPolicy"-style EMF statement is included
  # here unlike the ECS telemetry policy's EMFMetricsViaLogs statement).
  statement {
    sid = "XRayExport"
    actions = [
      "xray:PutTraceSegments",
      "xray:PutTelemetryRecords",
      "xray:GetSamplingRules",
      "xray:GetSamplingTargets",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_role_policy" "lambda_execution" {
  count  = var.enable_serverless ? 1 : 0
  name   = "order-events-consumer"
  role   = aws_iam_role.lambda_execution[0].id
  policy = data.aws_iam_policy_document.lambda_execution[0].json
}

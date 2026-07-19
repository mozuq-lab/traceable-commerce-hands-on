resource "aws_ecs_cluster" "lab" {
  name = var.project
}

locals {
  adot_image = "public.ecr.aws/aws-observability/aws-otel-collector:v0.43.0"

  # One ADOT sidecar definition shared by every task: the app sends OTLP to
  # localhost exactly as it does against the local collector.
  adot_container = {
    name      = "adot"
    image     = local.adot_image
    essential = true
    command   = ["--config=env:AOT_CONFIG_CONTENT"]
    environment = [
      { name = "AOT_CONFIG_CONTENT", value = file("${path.module}/adot-config.yaml") },
    ]
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.service["api"].name
        awslogs-region        = var.region
        awslogs-stream-prefix = "adot"
      }
    }
  }

  common_env = [
    { name = "APP_ENV", value = "aws" },
    { name = "APP_VERSION", value = var.image_tag },
    { name = "OTEL_EXPORTER_OTLP_ENDPOINT", value = "http://localhost:4317" },
  ]
}

resource "aws_ecs_task_definition" "api" {
  family                   = "${var.project}-api"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn

  container_definitions = jsonencode([
    {
      name         = "api"
      image        = "${aws_ecr_repository.service["api"].repository_url}:${var.image_tag}"
      essential    = true
      portMappings = [{ containerPort = 8080, protocol = "tcp" }]
      # local.order_events_env (serverless.tf) is [] unless
      # var.enable_serverless is true, so this concat() renders identically
      # to before the x2 exercise existed whenever the flag stays default.
      environment = concat(local.common_env, [
        { name = "API_PORT", value = "8080" },
        { name = "INVENTORY_MODE", value = "grpc" },
        { name = "INVENTORY_GRPC_ADDR", value = "inventory.commerce.local:50051" },
        { name = "INVENTORY_GRPC_TIMEOUT_MS", value = "2000" },
        { name = "DATALOADER_ENABLED", value = "true" },
        { name = "GRAPHQL_PLAYGROUND_ENABLED", value = "true" },
      ], local.order_events_env)
      secrets = [
        { name = "DATABASE_URL", valueFrom = aws_ssm_parameter.database_url.arn },
      ]
      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.service["api"].name
          awslogs-region        = var.region
          awslogs-stream-prefix = "app"
        }
      }
    },
    local.adot_container,
  ])
}

resource "aws_ecs_task_definition" "inventory" {
  family                   = "${var.project}-inventory"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn

  container_definitions = jsonencode([
    {
      name      = "inventory"
      image     = "${aws_ecr_repository.service["inventory"].repository_url}:${var.image_tag}"
      essential = true
      portMappings = [
        { containerPort = 50051, protocol = "tcp" },
        { containerPort = 8081, protocol = "tcp" },
      ]
      environment = concat(local.common_env, [
        { name = "INVENTORY_GRPC_PORT", value = "50051" },
        { name = "INVENTORY_PORT", value = "8081" },
      ])
      secrets = [
        { name = "DATABASE_URL", valueFrom = aws_ssm_parameter.database_url.arn },
      ]
      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.service["inventory"].name
          awslogs-region        = var.region
          awslogs-stream-prefix = "app"
        }
      }
    },
    merge(local.adot_container, {
      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.service["inventory"].name
          awslogs-region        = var.region
          awslogs-stream-prefix = "adot"
        }
      }
    }),
  ])
}

resource "aws_ecs_task_definition" "assistant" {
  family                   = "${var.project}-assistant"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn

  container_definitions = jsonencode([
    {
      name         = "assistant"
      image        = "${aws_ecr_repository.service["assistant"].repository_url}:${var.image_tag}"
      essential    = true
      portMappings = [{ containerPort = 8082, protocol = "tcp" }]
      environment = concat(local.common_env, [
        { name = "ASSISTANT_PORT", value = "8082" },
        { name = "ASSISTANT_GRAPHQL_URL", value = "http://api.commerce.local:8080/graphql" },
        { name = "ASSISTANT_OTLP_HTTP_ENDPOINT", value = "http://localhost:4318" },
        { name = "LLM_PROVIDER", value = "fake" },
      ])
      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.service["assistant"].name
          awslogs-region        = var.region
          awslogs-stream-prefix = "app"
        }
      }
    },
    merge(local.adot_container, {
      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.service["assistant"].name
          awslogs-region        = var.region
          awslogs-stream-prefix = "adot"
        }
      }
    }),
  ])
}

resource "aws_ecs_service" "api" {
  name            = "api"
  cluster         = aws_ecs_cluster.lab.id
  task_definition = aws_ecs_task_definition.api.arn
  desired_count   = 1
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = aws_subnet.public[*].id
    security_groups  = [aws_security_group.api.id]
    assign_public_ip = true
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.api.arn
    container_name   = "api"
    container_port   = 8080
  }

  service_registries {
    registry_arn = aws_service_discovery_service.service["api"].arn
  }

  depends_on = [aws_lb_listener.http]
}

resource "aws_ecs_service" "inventory" {
  name            = "inventory"
  cluster         = aws_ecs_cluster.lab.id
  task_definition = aws_ecs_task_definition.inventory.arn
  desired_count   = 1
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = aws_subnet.public[*].id
    security_groups  = [aws_security_group.inventory.id]
    assign_public_ip = true
  }

  service_registries {
    registry_arn = aws_service_discovery_service.service["inventory"].arn
  }
}

resource "aws_ecs_service" "assistant" {
  name            = "assistant"
  cluster         = aws_ecs_cluster.lab.id
  task_definition = aws_ecs_task_definition.assistant.arn
  desired_count   = 1
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = aws_subnet.public[*].id
    security_groups  = [aws_security_group.assistant.id]
    assign_public_ip = true
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.assistant.arn
    container_name   = "assistant"
    container_port   = 8082
  }

  depends_on = [aws_lb_listener.http]
}

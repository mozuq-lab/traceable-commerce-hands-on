# ECR repositories for the three service images. force_delete keeps
# `terraform destroy` clean in a lab where images are disposable.
resource "aws_ecr_repository" "service" {
  for_each     = toset(["api", "inventory", "assistant"])
  name         = "${var.project}/${each.key}"
  force_delete = true
}

# Database: smallest single-AZ Postgres. Publicly resolvable but security-
# group-restricted to the ECS tasks plus the learner's own CIDR so
# `make migrate-up` / `make seed` can run from the laptop (documented
# lab-only tradeoff — see docs/architecture.md M14).
resource "random_password" "db" {
  length  = 32
  special = false
}

resource "aws_db_subnet_group" "lab" {
  name       = var.project
  subnet_ids = aws_subnet.public[*].id
}

resource "aws_db_instance" "postgres" {
  identifier             = var.project
  engine                 = "postgres"
  engine_version         = "16"
  instance_class         = var.db_instance_class
  allocated_storage      = 20
  db_name                = "commerce"
  username               = "commerce"
  password               = random_password.db.result
  db_subnet_group_name   = aws_db_subnet_group.lab.name
  vpc_security_group_ids = [aws_security_group.rds.id]
  publicly_accessible    = true
  skip_final_snapshot    = true
  apply_immediately      = true
}

# The tasks read DATABASE_URL as a secret from SSM instead of embedding
# credentials in task definitions.
resource "aws_ssm_parameter" "database_url" {
  name  = "/${var.project}/database-url"
  type  = "SecureString"
  value = "postgres://commerce:${random_password.db.result}@${aws_db_instance.postgres.address}:5432/commerce?sslmode=require"
}

resource "aws_cloudwatch_log_group" "service" {
  for_each          = toset(["api", "inventory", "assistant"])
  name              = "/ecs/${var.project}/${each.key}"
  retention_in_days = 7
}

# Private DNS so the API finds inventory (gRPC) and the assistant finds the
# API without hardcoded IPs: <service>.commerce.local.
resource "aws_service_discovery_private_dns_namespace" "lab" {
  name = "commerce.local"
  vpc  = aws_vpc.lab.id
}

resource "aws_service_discovery_service" "service" {
  for_each = toset(["api", "inventory"])
  name     = each.key

  dns_config {
    namespace_id = aws_service_discovery_private_dns_namespace.lab.id
    dns_records {
      type = "A"
      ttl  = 10
    }
  }

  health_check_custom_config {
    failure_threshold = 1
  }
}

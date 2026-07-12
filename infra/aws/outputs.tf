output "alb_dns_name" {
  description = "Public entry point: http://<this>/ (API) and /assistant/ask"
  value       = aws_lb.lab.dns_name
}

output "ecr_repository_urls" {
  description = "Push targets for the three service images"
  value       = { for k, r in aws_ecr_repository.service : k => r.repository_url }
}

output "rds_endpoint" {
  description = "PostgreSQL endpoint (reachable from allowed_client_cidr for migrate/seed)"
  value       = aws_db_instance.postgres.address
}

output "database_url_ssm_parameter" {
  description = "SSM parameter holding the full DATABASE_URL (SecureString)"
  value       = aws_ssm_parameter.database_url.name
}

output "ecs_cluster_name" {
  value = aws_ecs_cluster.lab.name
}

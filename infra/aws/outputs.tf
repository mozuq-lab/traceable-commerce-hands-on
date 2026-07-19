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

# x2 exercise outputs: null (not absent — outputs always exist, just with a
# null value) whenever var.enable_serverless is false, so `terraform output`
# stays harmless for existing M14 users who never touch the flag.
output "order_events_queue_name" {
  description = "SQS queue name for the x2 serverless exercise (null unless enable_serverless=true)"
  value       = var.enable_serverless ? aws_sqs_queue.order_events[0].name : null
}

output "order_events_queue_url" {
  description = "SQS queue URL for the x2 serverless exercise (null unless enable_serverless=true)"
  value       = var.enable_serverless ? aws_sqs_queue.order_events[0].url : null
}

output "order_events_lambda_function_name" {
  description = "Lambda consumer function name for the x2 serverless exercise (null unless enable_serverless=true)"
  value       = var.enable_serverless ? aws_lambda_function.order_events_consumer[0].function_name : null
}

variable "region" {
  description = "AWS region to deploy the lab into"
  type        = string
  default     = "ap-northeast-1"
}

variable "project" {
  description = "Name prefix for every resource"
  type        = string
  default     = "traceable-commerce"
}

variable "image_tag" {
  description = "Tag of the images pushed to ECR (see docs/labs/m14-aws.md)"
  type        = string
  default     = "m14"
}

# Lab-only convenience: the RDS instance is publicly reachable but the
# security group admits nothing except the ECS tasks and this CIDR. Set it to
# <your-ip>/32 so `make migrate-up` / `make seed` work from your laptop.
variable "allowed_client_cidr" {
  description = "CIDR allowed to reach RDS directly (your laptop, /32)"
  type        = string
  default     = "127.0.0.1/32"
}

variable "db_instance_class" {
  description = "RDS instance class (smallest ARM class by default)"
  type        = string
  default     = "db.t4g.micro"
}

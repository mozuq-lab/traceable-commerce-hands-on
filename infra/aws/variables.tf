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

# x2 exercise (docs/labs/x2-aws-serverless.md): SQS + Lambda + event source
# mapping, opt-in and off by default so existing M14 users see zero cost and
# zero plan diff. See serverless.tf for the guarded resources.
variable "enable_serverless" {
  description = "Opt into the x2 serverless exercise (SQS + Lambda consumer). Off by default: every resource it guards is absent, so a disabled plan is a no-op for existing M14 users."
  type        = bool
  default     = false
}

# The ADOT Lambda extension layer is published per region/architecture and
# has no stable "latest" alias, so it cannot be defaulted — the learner picks
# it up from the AWS docs (see docs/labs/x2-aws-serverless.md once enabling).
# The validation below only fires when the exercise is actually turned on;
# cross-variable references in validation conditions need Terraform >= 1.9
# (versions.tf only pins >= 1.9.0; the exact patch version, 1.9.8, is pinned
# separately by the Makefile's TF_IMAGE for the containerized `make tf-*`
# run — see Makefile, not this file's sibling versions.tf).
variable "adot_lambda_layer_arn" {
  description = "ARN of the ADOT Lambda layer (region/arch-specific), required when enable_serverless is true"
  type        = string
  default     = ""

  validation {
    condition     = !var.enable_serverless || length(var.adot_lambda_layer_arn) > 0
    error_message = "adot_lambda_layer_arn must be set to your region/arch's published ADOT Lambda layer ARN when enable_serverless is true."
  }
}

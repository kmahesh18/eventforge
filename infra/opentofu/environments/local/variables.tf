variable "aws_region" {
  type    = string
  default = "us-east-1"
}

variable "emulator_endpoint" {
  type        = string
  default     = "http://127.0.0.1:4566"
  description = "Localhost-only AWS-compatible emulator endpoint."
}

variable "artifact_bucket_name" {
  type    = string
  default = "eventforge-artifacts"
}

variable "sqs_queue_name" {
  type    = string
  default = "eventforge-jobs"
}

variable "sqs_dlq_name" {
  type    = string
  default = "eventforge-jobs-dlq"
}

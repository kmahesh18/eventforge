terraform {
  required_version = ">= 1.8.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.80"
    }
  }
}

# Safety guard: explicitly bound to localhost emulator with dummy credentials.
# skip_credentials_validation + skip_metadata_api_check + skip_requesting_account_id
# prevent any fallback to ambient cloud credentials or real AWS endpoints.
provider "aws" {
  region                      = var.aws_region
  access_key                  = "test"
  secret_key                  = "test"
  s3_use_path_style           = true
  skip_credentials_validation = true
  skip_metadata_api_check     = true
  skip_requesting_account_id  = true

  endpoints {
    s3  = var.emulator_endpoint
    sqs = var.emulator_endpoint
  }
}

module "artifact_storage" {
  source      = "../../modules/storage"
  bucket_name = var.artifact_bucket_name
}

module "job_messaging" {
  source     = "../../modules/messaging"
  queue_name = var.sqs_queue_name
  dlq_name   = var.sqs_dlq_name
}

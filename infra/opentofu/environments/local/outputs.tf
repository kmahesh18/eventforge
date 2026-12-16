output "artifact_bucket_name" {
  value = module.artifact_storage.bucket_name
}

output "artifact_bucket_arn" {
  value = module.artifact_storage.bucket_arn
}

output "sqs_queue_url" {
  value = module.job_messaging.queue_url
}

output "sqs_dlq_url" {
  value = module.job_messaging.dlq_url
}

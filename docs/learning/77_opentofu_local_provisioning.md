# 77 — OpenTofu Local Provisioning & Safety Guards

## What Problem It Solves
You want to write and test real OpenTofu (Linux Foundation open-source Terraform fork) modules locally without spending a cent or risking accidental mutation of a real AWS account.

## How It Works Internally
`infra/opentofu/environments/local/main.tf` configures the AWS provider with explicit safety locks:
- `access_key = "test"`, `secret_key = "test"`
- `skip_credentials_validation = true`, `skip_metadata_api_check = true`, `skip_requesting_account_id = true`
- `endpoints { s3 = "http://127.0.0.1:4566", sqs = "http://127.0.0.1:4566" }`
- `.gitignore` excludes `**/*.tfstate*` and `**/.terraform/`.

## Inspect & Experiment
```bash
make aws-local-up
make tofu-plan
make tofu-apply
```

## Interview Question
Why must `.tfstate` files be excluded from Git and stored in an encrypted remote backend with state locking in production?

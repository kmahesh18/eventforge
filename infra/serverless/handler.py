#!/usr/bin/env python3
"""
EventForge Phase 5 — Local Serverless Function Demonstration.

Simulates an S3 ObjectCreated event handler that inspects an uploaded artifact
and submits an authorized EventForge job (e.g. file.blake3) via the REST API.
Runs 100% locally with zero paid cloud runtimes.
"""

import json
import os
import urllib.request
from typing import Any, Dict


def lambda_handler(event: Dict[str, Any], _context: Any = None) -> Dict[str, Any]:
    api_url = os.environ.get("EVENTFORGE_API_URL", "http://127.0.0.1:8080").rstrip("/")
    api_key = os.environ.get("EVENTFORGE_API_KEY", "")
    records = event.get("Records", [])

    dispatched = []
    for rec in records:
        s3_info = rec.get("s3", {})
        bucket = s3_info.get("bucket", {}).get("name", "eventforge-artifacts")
        obj = s3_info.get("object", {})
        key = obj.get("key", "")
        artifact_id = obj.get("artifact_id")
        size = obj.get("size", 0)

        entry = {"bucket": bucket, "key": key, "size": size, "submitted_job_id": None}
        if artifact_id and api_key:
            payload = json.dumps({
                "type": "file.blake3",
                "input_artifact_id": artifact_id,
                "requested_runtime": "rust",
                "priority": "normal",
                "payload": {},
            }).encode("utf-8")
            req = urllib.request.Request(
                f"{api_url}/api/v1/jobs",
                data=payload,
                method="POST",
                headers={
                    "Content-Type": "application/json",
                    "Authorization": f"Bearer {api_key}",
                },
            )
            with urllib.request.urlopen(req, timeout=10) as resp:
                body = json.loads(resp.read().decode("utf-8"))
                entry["submitted_job_id"] = body.get("id")
        dispatched.append(entry)

    return {"statusCode": 200, "dispatched": dispatched}


if __name__ == "__main__":
    sample_event = {
        "Records": [
            {
                "eventName": "ObjectCreated:Put",
                "s3": {
                    "bucket": {"name": os.environ.get("S3_BUCKET", "eventforge-artifacts")},
                    "object": {
                        "key": os.environ.get("DEMO_OBJECT_KEY", "ab/demo-artifact.png"),
                        "artifact_id": os.environ.get("DEMO_ARTIFACT_ID", ""),
                        "size": 1024,
                    },
                },
            }
        ]
    }
    print(json.dumps(lambda_handler(sample_event), indent=2))

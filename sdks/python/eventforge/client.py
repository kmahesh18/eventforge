from __future__ import annotations

import hashlib
import hmac
import json
import os
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from dataclasses import dataclass
from pathlib import Path
from typing import Any


class EventForgeError(Exception):
    def __init__(self, message: str, status_code: int = 0, code: str = "ERROR"):
        super().__init__(message)
        self.status_code = status_code
        self.code = code


class AuthError(EventForgeError):
    pass


class PermissionDeniedError(EventForgeError):
    pass


class ValidationError(EventForgeError):
    pass


class NotFoundError(EventForgeError):
    pass


class RateLimitError(EventForgeError):
    pass


def verify_webhook_signature(secret: str, signature_header: str, payload: bytes) -> bool:
    """Verify EventForge's X-EventForge-Signature (t=<unix>,v1=<hex>) HMAC-SHA256 header."""
    ts: str | None = None
    sig: str | None = None
    for part in signature_header.split(","):
        k, _, v = part.strip().partition("=")
        if k == "t":
            ts = v
        elif k == "v1":
            sig = v
    if not ts or not sig:
        return False
    expected = hmac.new(secret.encode("utf-8"), f"{ts}.".encode("utf-8") + payload, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, sig)


@dataclass
class Artifact:
    id: str
    original_filename: str
    content_type: str
    byte_size: int
    sha256: str
    raw: dict[str, Any]


class JobHandle:
    def __init__(self, client: EventForge, data: dict[str, Any]):
        self._client = client
        self.data = data

    @property
    def id(self) -> str:
        return str(self.data["id"])

    @property
    def status(self) -> str:
        return str(self.data["status"])

    @property
    def result(self) -> dict[str, Any] | None:
        return self.data.get("result")

    @property
    def output_artifact_id(self) -> str | None:
        return self.data.get("output_artifact_id")

    def refresh(self) -> JobHandle:
        self.data = self._client._request("GET", f"/api/v1/jobs/{self.id}")
        return self

    def wait(self, timeout: float = 60.0, poll_interval: float = 0.3) -> JobHandle:
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            self.refresh()
            if self.status in ("succeeded", "failed", "dead_lettered", "cancelled"):
                return self
            time.sleep(poll_interval)
        raise TimeoutError(f"Timed out waiting for job {self.id} (last status={self.status})")

    def download(self, dest_path: str | Path) -> Path:
        art_id = self.output_artifact_id
        if not art_id:
            raise EventForgeError(f"Job {self.id} has no output_artifact_id")
        return self._client.artifacts.download(art_id, dest_path)


class ArtifactsAPI:
    def __init__(self, client: EventForge):
        self._client = client

    def upload(self, file_path: str | Path) -> Artifact:
        p = Path(file_path)
        data = p.read_bytes()
        boundary = f"----EventForgeBoundary{uuid.uuid4().hex}"
        body = (
            f"--{boundary}\r\n"
            f'Content-Disposition: form-data; name="file"; filename="{p.name}"\r\n'
            f"Content-Type: application/octet-stream\r\n\r\n"
        ).encode("utf-8") + data + f"\r\n--{boundary}--\r\n".encode("utf-8")

        res = self._client._request(
            "POST",
            "/api/v1/artifacts",
            raw_body=body,
            content_type=f"multipart/form-data; boundary={boundary}",
        )
        return Artifact(
            id=res["id"],
            original_filename=res.get("original_filename", p.name),
            content_type=res.get("content_type", "application/octet-stream"),
            byte_size=int(res.get("byte_size", len(data))),
            sha256=res.get("sha256", ""),
            raw=res,
        )

    def download(self, artifact_id: str, dest_path: str | Path) -> Path:
        raw = self._client._request_bytes("GET", f"/api/v1/artifacts/{artifact_id}/download")
        out = Path(dest_path)
        out.write_bytes(raw)
        return out


class JobsAPI:
    def __init__(self, client: EventForge):
        self._client = client

    def submit(
        self,
        job_type: str,
        *,
        artifact_id: str | None = None,
        runtime: str = "auto",
        priority: str = "normal",
        idempotency_key: str | None = None,
        **payload: Any,
    ) -> JobHandle:
        body: dict[str, Any] = {
            "type": job_type,
            "requested_runtime": runtime,
            "priority": priority,
            "payload": payload,
        }
        if artifact_id:
            body["input_artifact_id"] = artifact_id
        if idempotency_key:
            body["idempotency_key"] = idempotency_key
        res = self._client._request("POST", "/api/v1/jobs", json_body=body)
        return JobHandle(self._client, res)

    def get(self, job_id: str) -> JobHandle:
        return JobHandle(self._client, self._client._request("GET", f"/api/v1/jobs/{job_id}"))

    def list(self, *, status: str | None = None, limit: int = 20, offset: int = 0) -> dict[str, Any]:
        qs: dict[str, Any] = {"limit": limit, "offset": offset}
        if status:
            qs["status"] = status
        return self._client._request("GET", f"/api/v1/jobs?{urllib.parse.urlencode(qs)}")

    def cancel(self, job_id: str) -> JobHandle:
        return JobHandle(self._client, self._client._request("POST", f"/api/v1/jobs/{job_id}/cancel"))

    def retry(self, job_id: str) -> JobHandle:
        return JobHandle(self._client, self._client._request("POST", f"/api/v1/jobs/{job_id}/retry"))


class WorkflowsAPI:
    def __init__(self, client: EventForge):
        self._client = client

    def list(self) -> list[dict[str, Any]]:
        return self._client._request("GET", "/api/v1/workflows").get("items", [])

    def run(self, workflow_id: str, *, artifact_id: str | None = None) -> dict[str, Any]:
        body: dict[str, Any] = {}
        if artifact_id:
            body["input_artifact_id"] = artifact_id
        return self._client._request("POST", f"/api/v1/workflows/{workflow_id}/runs", json_body=body)

    def get_run(self, run_id: str) -> dict[str, Any]:
        return self._client._request("GET", f"/api/v1/workflow-runs/{run_id}")


class EventForge:
    def __init__(
        self,
        api_key: str | None = None,
        base_url: str = "http://127.0.0.1:8080",
        project_id: str | None = None,
        timeout: float = 30.0,
    ):
        self.api_key = api_key or os.environ.get("EVENTFORGE_API_KEY", "")
        self.base_url = base_url.rstrip("/")
        self.project_id = project_id or os.environ.get("EVENTFORGE_PROJECT_ID")
        self.timeout = timeout
        self.artifacts = ArtifactsAPI(self)
        self.jobs = JobsAPI(self)
        self.workflows = WorkflowsAPI(self)

    def _headers(self, content_type: str | None = None) -> dict[str, str]:
        h: dict[str, str] = {"User-Agent": "eventforge-python-sdk/0.4.0"}
        if content_type:
            h["Content-Type"] = content_type
        if self.api_key:
            h["Authorization"] = f"Bearer {self.api_key}"
        if self.project_id:
            h["X-Project-ID"] = self.project_id
        return h

    def _request_bytes(
        self,
        method: str,
        path: str,
        *,
        json_body: dict[str, Any] | None = None,
        raw_body: bytes | None = None,
        content_type: str | None = None,
    ) -> bytes:
        data = raw_body
        ct = content_type
        if json_body is not None:
            data = json.dumps(json_body).encode("utf-8")
            ct = "application/json"
        req = urllib.request.Request(self.base_url + path, data=data, headers=self._headers(ct), method=method)
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                return resp.read()
        except urllib.error.HTTPError as e:
            body_text = e.read().decode("utf-8", errors="replace")
            code = "HTTP_ERROR"
            msg = body_text or f"HTTP {e.code}"
            try:
                parsed = json.loads(body_text)
                if "error" in parsed:
                    code = parsed["error"].get("code", code)
                    msg = parsed["error"].get("message", msg)
            except Exception:
                pass
            if e.code == 401:
                raise AuthError(msg, e.code, code) from None
            if e.code == 403:
                raise PermissionDeniedError(msg, e.code, code) from None
            if e.code == 404:
                raise NotFoundError(msg, e.code, code) from None
            if e.code == 422:
                raise ValidationError(msg, e.code, code) from None
            if e.code == 429:
                raise RateLimitError(msg, e.code, code) from None
            raise EventForgeError(msg, e.code, code) from None

    def _request(
        self,
        method: str,
        path: str,
        *,
        json_body: dict[str, Any] | None = None,
        raw_body: bytes | None = None,
        content_type: str | None = None,
    ) -> Any:
        raw = self._request_bytes(
            method, path, json_body=json_body, raw_body=raw_body, content_type=content_type
        )
        return json.loads(raw.decode("utf-8"))

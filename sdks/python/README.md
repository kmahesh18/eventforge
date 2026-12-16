# EventForge Python SDK

Zero-dependency typed Python 3.10+ SDK for EventForge.

## Local Installation (Isolated Venv)
```bash
python3 -m venv .venv
source .venv/bin/activate
pip install -e sdks/python
```

## Quick Example
```python
from eventforge import EventForge

client = EventForge(
    api_key="ef_live_...",
    base_url="http://127.0.0.1:8080",
)

artifact = client.artifacts.upload("testdata/sample-editorial.png")
job = client.jobs.submit("image.resize", artifact_id=artifact.id, width=640, runtime="rust")
result = job.wait()
result.download("output.png")
```

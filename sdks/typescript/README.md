# EventForge TypeScript SDK (`@eventforge/sdk`)

Zero-runtime-dependency TypeScript SDK for Node 20+ server-side integrations.

## Local Build & Test
```bash
cd sdks/typescript
pnpm install
pnpm build
pnpm test
```

## Quick Example
```ts
import { EventForgeClient, verifyWebhookSignature } from '@eventforge/sdk';

const client = new EventForgeClient({
  apiKey: process.env.EVENTFORGE_API_KEY,
  baseUrl: 'http://127.0.0.1:8080',
});

const art = await client.uploadArtifact('testdata/sample-editorial.png');
const job = await client.submitJob({
  type: 'image.resize',
  inputArtifactId: art.id,
  runtime: 'rust',
  payload: { width: 640, preserve_aspect_ratio: true },
});
const done = await client.waitForJob(job.id);
if (done.output_artifact_id) {
  await client.downloadArtifact(done.output_artifact_id, 'output.png');
}
```

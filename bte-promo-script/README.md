# BTE Promo Script

PocketFM BTE promo pipeline — API, finish tool, deploy manifests, and config.

**Infrastructure handoff:** [deploy/HANDOFF-INFRA.md](deploy/HANDOFF-INFRA.md) (start here for infra)  
**Architecture reference:** [INFRA-README.md](INFRA-README.md)

## Layout

```
bte-promo-script/
  secrets.env.example   secret key template (infra → K8s)
  api/                  promo-api HTTP service
  madeye-proxy/         Anthropic → OpenAI proxy to MadEye
  tools/
    finish/             promo-finish CLI (runs on Polecat)
    sourcefetch/        episode doc download init (Polecat)
  repos/
    bte-promo-script-repo/   promo pipeline tool (workflows, canon, PROMO_FINISH)
  deploy/
    bte-promo-script.yaml   K8s Deployment + Service + RBAC
    madeye-proxy.yaml       madeye-proxy Deployment + Service
    rig.yaml                Rig CR (apply as-is)
    secrets.example.yaml    K8s secret templates (infra fills from Vault)
    HANDOFF-INFRA.md        infra handoff (flow, services, images, secrets, deploy)
  README.md
```

## Flow

1. GenAxis → `POST /v1/promo/generate` → Polecat + `PROMO_SCRIPT_STARTED`
2. Polecat uses a **static pipeline** at `/workspace/promo-tool` (baked into `polecat-agent`, no git clone); Claude runs W2→W3→W4
3. `promo-finish finish map=… briefs=… script=… receipt=…` → `PROMO_SCRIPT_COMPLETED`

Finish instructions: `repos/bte-promo-script-repo/scripts/PROMO_FINISH.md`

## Config

| Type | Location |
|------|----------|
| Infra secrets | K8s secrets (`genaxis-auth`, `madeye-proxy-secrets`) — injected by infra |
| Non-secret constants | `api/defaults.go` (rig, proxy URL, MadEye email, proxy key) |

**K8s secrets (injected into pods via `secretKeyRef`):**

| Secret | Key | Pod env | Purpose |
|--------|-----|---------|---------|
| `genaxis-auth` | `api-key` | `GENAXIS_API_KEY` | promo-api → GenAxis |
| `madeye-proxy-secrets` | `MADEYE_API_KEY` | `MADEYE_API_KEY` | madeye-proxy → MadEye |

**K8s env (not secrets):** `MADEYE_BASE_URL` on madeye-proxy (host only; `/v1` appended in app).

**`defaults.go` constants (committed, not in `.env`):**

| Constant | Purpose |
|----------|---------|
| `DefaultMadEyeUserEmail` | MadEye metadata |
| `DefaultProxyMasterKey` | Polecats → madeye-proxy auth |
| `DefaultMadEyeProxyURL` | In-cluster proxy URL |

Upload/S3: stub — logs paths, returns hardcoded URLs until real S3 (`api/s3.go`).

## Deploy (infra)

1. Build/push `gastown-operator`, `madeye-proxy`, `promo-api`, `polecat-agent` to registry
2. Create K8s secrets from Vault/CI — see `deploy/secrets.example.yaml`
3. Apply `deploy/madeye-proxy.yaml` — set registry image, `MADEYE_BASE_URL`, `PROXY_MASTER_KEY`, `MADEYE_USER_EMAIL`
4. Apply `deploy/bte-promo-script.yaml` — set registry images; expose via Ingress for GenAxis
5. Apply Rig from `deploy/rig.yaml`
6. Smoke: `POST /v1/promo/generate` → STARTED → Claude → `promo-finish` → COMPLETED

**Step-by-step:** [deploy/HANDOFF-INFRA.md](deploy/HANDOFF-INFRA.md)

**Local Docker Desktop testing:** use branch `bte-promo-local-test` (includes deploy scripts, dev-save, webhook catcher).

## Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| `POST` | `/v1/promo/generate` | Start job |
| `GET` | `/v1/promo/jobs/{name}` | Job status |
| `POST` | `/v1/promo/jobs/{name}/upload` | Upload files → `artifacts[]` |
| `POST` | `/v1/promo/jobs/{name}/webhook` | GenAxis completed webhook |
| `POST` | `/v1/promo/jobs/{name}/complete` | Upload + webhook |

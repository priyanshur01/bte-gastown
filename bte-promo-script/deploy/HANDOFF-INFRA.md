# BTE Promo Stack — Infrastructure Handoff

Everything infra needs to deploy the GenAxis → promo script pipeline on Kubernetes.

**Repo path:** `gastown-operator/bte-promo-script/deploy/`  
**Namespace:** `bte-gastown` (single namespace for operator + all promo services)

---

## At a glance

| Item | Value |
|------|-------|
| Namespace | `bte-gastown` |
| Images to build | 4 (see [§4](#4-docker-images)) |
| K8s secrets | 2 (from Vault/CI) |
| Manifests to apply | 4 yaml files in this folder |
| External exposure | Ingress/LB → **promo-api** only |
| Local dev testing | branch `bte-promo-local-test` (not for prod) |

### What infra does **not** need (local dev only — ignore for prod)

| Item | Why ignore |
|------|------------|
| Branch `bte-promo-local-test` | Docker Desktop deploy scripts, dev-save, webhook catcher, NodePort — app team local E2E only |
| `secrets.env.example`, `.env` | Local secret templates — prod uses `secrets.example.yaml` + Vault |
| `deploy/litellm/` (if present) | Old LiteLLM path — replaced by `madeye-proxy` |
| Docker Desktop / Kind | Not part of prod cluster deploy |
| Any `REPLACE_*` in local-test scripts | Only fill placeholders in **`deploy/*.yaml`** on this handoff |

Infra deploys from **`bte-promo-script/deploy/`** on **`main`** only. No Docker Desktop setup required.

---

## 1. End-to-end flow

GenAxis sends a promo job. promo-api starts a worker pod (Polecat). Claude runs the promo pipeline, calls MadEye for LLM, then hands results back to GenAxis via webhooks.

```
GenAxis
  │
  │  POST /v1/promo/generate
  ▼
promo-api  (:8080)  ──────────────────────────────►  GenAxis webhook
  │  creates Polecat CR                              PROMO_SCRIPT_STARTED
  ▼
gastown-operator  →  polecat pod  (namespace: bte-gastown)
  │
  ├─ init: copy promo tool → /workspace/promo-tool
  │
  └─ claude (Claude Code)
        │
        ├─ LLM calls ──►  madeye-proxy (:4000)  ──►  MadEye (external)
        │
        └─ when done ──►  promo-finish finish …
                              │
                              ├─ POST promo-api /upload   (S3 stub today)
                              └─ POST promo-api /webhook
                                      │
                                      ▼
                              GenAxis webhook  PROMO_SCRIPT_COMPLETED
```

### Step-by-step

| # | What happens | Caller → callee |
|---|--------------|-----------------|
| 1 | GenAxis starts a job | GenAxis → promo-api `POST /v1/promo/generate` |
| 2 | promo-api creates a Polecat CR + fires start webhook | promo-api → K8s API, promo-api → GenAxis |
| 3 | Operator spawns worker pod | gastown-operator → polecat pod |
| 4 | Claude runs promo workflows (W1–W4) | Claude Code in pod |
| 5 | Every LLM call goes through our proxy | Claude → madeye-proxy → MadEye |
| 6 | Claude runs `promo-finish finish` (upload + webhook) | promo-finish → promo-api |
| 7 | promo-api notifies GenAxis job is done | promo-api → GenAxis |

Claude **never** calls GenAxis, S3, or MadEye directly.

---

## 2. Services

All services run in namespace **`bte-gastown`**.

| Service | Port | K8s type | Exposed externally? | Who calls it |
|---------|------|----------|----------------------|--------------|
| **promo-api** | 8080 | Deployment + Service | **Yes** — Ingress/LB for GenAxis | GenAxis, promo-finish (in-cluster) |
| **madeye-proxy** | 4000 | Deployment + Service | No — ClusterIP only | Claude Code in polecat pods |
| **gastown-operator** | — | Deployment (controller) | No | Watches Polecat/Rig CRs |
| **polecat pods** | — | Pod per job | No | Created dynamically by operator |
| **MadEye** | 443 | External SaaS | Egress from madeye-proxy | madeye-proxy only |

### In-cluster DNS (no infra config needed — baked into manifests)

| URL | Used by |
|-----|---------|
| `http://promo-api.bte-gastown.svc:8080` | promo-finish |
| `http://madeye-proxy.bte-gastown.svc:4000` | Claude Code (via `ANTHROPIC_BASE_URL`) |

### MadEye proxy (why it exists)

Claude Code speaks **Anthropic API**. MadEye speaks **OpenAI API**.  
`madeye-proxy` translates between them — we own this code (`bte-promo-script/madeye-proxy/`). No LiteLLM.

```
Claude Code  ──Anthropic API──►  madeye-proxy  ──OpenAI API──►  MadEye
               PROXY_MASTER_KEY                  MADEYE_API_KEY
```

---

## 3. Manifest files (this folder)

| File | Purpose | Infra action |
|------|---------|--------------|
| `secrets.example.yaml` | K8s secret templates | Fill `REPLACE_*` from Vault, apply |
| `rig.yaml` | Gastown Rig CR (workspace definition) | **Apply as-is** (optional: tune `maxPolecats`) |
| `madeye-proxy.yaml` | Proxy Deployment + Service | Fill `REPLACE_*`, apply |
| `bte-promo-script.yaml` | promo-api Deployment + Service + RBAC | Fill `REPLACE_*`, apply |

**Operator** is deployed separately from repo root (see [§7](#7-deploy-steps)).

---

## 4. Docker images

CI builds and pushes all four. Infra only needs registry URLs + tags in the yaml.

| Image | Dockerfile | What it runs |
|-------|------------|--------------|
| `gastown-operator` | repo root `Dockerfile` | K8s controller — creates/manages polecat pods |
| `madeye-proxy` | `bte-promo-script/madeye-proxy/Dockerfile` | Anthropic ↔ OpenAI ↔ MadEye proxy |
| `promo-api` | `bte-promo-script/api/Dockerfile` | HTTP API — receives GenAxis jobs, creates Polecats |
| `polecat-agent` | `images/polecat-agent/Dockerfile` | Worker image — Claude Code + promo tool + `promo-finish` + `sourcefetch` |

Polecat pods pull `polecat-agent` per job (image URL set via `AGENT_IMAGE` env on promo-api).

---

## 5. Secrets, env vars & config

Config lives in **three places**. Only two need infra action.

### 5.1 K8s Secrets — from Vault/CI (sensitive)

Template: `secrets.example.yaml`

| K8s Secret | Key in secret | Becomes env var | Pod | Purpose |
|------------|---------------|-----------------|-----|---------|
| `madeye-proxy-secrets` | `MADEYE_API_KEY` | `MADEYE_API_KEY` | madeye-proxy | Authenticate to MadEye API |
| `genaxis-auth` | `api-key` | `GENAXIS_API_KEY` | promo-api | Authenticate webhooks to GenAxis |

Replace `REPLACE_MADEYE_API_KEY` and `REPLACE_GENAXIS_API_KEY` before apply, or wire via External Secrets Operator.

### 5.2 Deployment env — infra sets in yaml (not secrets)

Set these in `madeye-proxy.yaml` and `bte-promo-script.yaml` (search for `REPLACE_*`):

| Variable | File | Example | Notes |
|----------|------|---------|-------|
| `REPLACE_REGISTRY/...:TAG` | both yaml files | `ghcr.io/pocketfm/madeye-proxy:v1.0.0` | All image references |
| `MADEYE_BASE_URL` | `madeye-proxy.yaml` | `https://madeye-dev.internal.pocketfm.org` | **Host only** — app appends `/v1/chat/completions`. Same name as GenAxis. |
| `PROXY_MASTER_KEY` | `madeye-proxy.yaml` | e.g. `sk-prod-madeye-proxy` | Internal gate — must match value promo-api sends to polecats (see §5.3) |
| `MADEYE_USER_EMAIL` | `madeye-proxy.yaml` | service account email | MadEye request metadata |
| `AGENT_IMAGE` | `bte-promo-script.yaml` | `ghcr.io/pocketfm/polecat-agent:v1.0.0` | Worker image for each job |

**promo-api env** (already set in yaml — verify, don't change unless needed):

| Variable | Value in yaml | Notes |
|----------|---------------|-------|
| `NAMESPACE` | `bte-gastown` | Where Polecats are created |
| `MADEYE_PROXY_URL` | `http://madeye-proxy.bte-gastown.svc:4000` | In-cluster proxy |
| `GENAXIS_API_KEY` | from secret `genaxis-auth` | — |
| `PORT` | `8080` | — |

### 5.3 Code defaults — app team owns (infra does NOT set)

Baked into `bte-promo-script/api/defaults.go`. Change requires app rebuild + redeploy promo-api.

| Constant | Current value | Used for |
|----------|---------------|----------|
| `DefaultRigName` | `promo-script-tool` | Must match `rig.yaml` metadata.name |
| `DefaultGenAxisURL` | `https://gen-axis.pocketfm.com` | Webhook target (override: `GENAXIS_WEBHOOK_URL` env) |
| `DefaultProxyMasterKey` | `sk-local-madeye-proxy` | Sent to polecats as `ANTHROPIC_AUTH_TOKEN` — **must match `PROXY_MASTER_KEY` on madeye-proxy** |
| `DefaultMadEyeUserEmail` | app-team email | Fallback if not set on proxy Deployment |

> **Important:** `PROXY_MASTER_KEY` (madeye-proxy yaml) and `DefaultProxyMasterKey` (Go code) must be the **same value**. This is not a real Anthropic or MadEye key — it's an internal gate so only our polecats can call the proxy.

### 5.4 Polecat env — set automatically by promo-api (infra does nothing)

When a job starts, promo-api injects these into the polecat pod:

| Env var | Source | Purpose |
|---------|--------|---------|
| `ANTHROPIC_BASE_URL` | `MADEYE_PROXY_URL` on promo-api | Points Claude at madeye-proxy |
| `ANTHROPIC_AUTH_TOKEN` | `DefaultProxyMasterKey` in code | Proxy gate key |
| `ANTHROPIC_*_MODEL` | hardcoded `claude-opus-4-8` | Force all tiers to MadEye opus |
| `PROMO_API_URL` | defaults | promo-finish calls back to promo-api |
| `PROMO_JOB_NAME` | from request | Job identifier |
| `GENAXIS_REQUEST_ID` | from request | Webhook correlation |
| `PROMO_WORKSPACE_PATH` | `/workspace/promo-tool` | Pipeline root in pod |

---

## 6. Two keys on the LLM path (common confusion)

| Key | Who sends it | Who validates | What it is |
|-----|--------------|---------------|------------|
| `PROXY_MASTER_KEY` | Claude as `Authorization: Bearer` | madeye-proxy | **Our internal gate** — not Anthropic, not MadEye |
| `MADEYE_API_KEY` | madeye-proxy as `Authorization: Bearer` | MadEye | **Real upstream LLM key** — from Vault |

---

## 7. Deploy steps

Apply in this order. Replace every `REPLACE_*` first.

```bash
# ── Step 1: Namespace ──────────────────────────────────────────────
kubectl create namespace bte-gastown --dry-run=client -o yaml | kubectl apply -f -

# ── Step 2: Operator (CRDs + controller) ───────────────────────────
# Deploy into bte-gastown so GASTOWN_NAMESPACE matches polecat namespace.
cd <repo-root>/config/default
kustomize edit set namespace bte-gastown
cd <repo-root>
make install
make deploy IMG=<registry/gastown-operator:tag>

# ── Step 3: Secrets (from Vault) ───────────────────────────────────
# Edit secrets.example.yaml → apply
kubectl apply -f bte-promo-script/deploy/secrets.example.yaml

# ── Step 4: Rig (workspace — apply as-is) ──────────────────────────
kubectl apply -f bte-promo-script/deploy/rig.yaml

# ── Step 5: madeye-proxy ───────────────────────────────────────────
# Edit madeye-proxy.yaml (image, MADEYE_BASE_URL, PROXY_MASTER_KEY, MADEYE_USER_EMAIL)
kubectl apply -f bte-promo-script/deploy/madeye-proxy.yaml

# ── Step 6: promo-api ──────────────────────────────────────────────
# Edit bte-promo-script.yaml (promo-api image, AGENT_IMAGE)
kubectl apply -f bte-promo-script/deploy/bte-promo-script.yaml

# ── Step 7: Ingress (infra-owned — no manifest in repo) ──────────
# Point GenAxis at: POST https://<your-host>/v1/promo/generate
# Backend: promo-api.bte-gastown.svc:8080
```

### Network requirements

| Direction | From | To | Notes |
|-----------|------|-----|-------|
| Ingress | GenAxis (external) | promo-api:8080 | Only external entry point |
| In-cluster | promo-finish | promo-api:8080 | Automatic |
| In-cluster | Claude Code | madeye-proxy:4000 | Automatic |
| Egress | madeye-proxy | `MADEYE_BASE_URL` host | Allow HTTPS outbound |
| Egress | promo-api | GenAxis webhook URL | Allow HTTPS outbound |

---

## 8. Smoke test

After deploy, confirm the full loop:

```bash
curl -X POST https://<ingress-host>/v1/promo/generate \
  -H "Content-Type: application/json" \
  -d '{"job_name":"smoke-01","request_id":"smoke-01","prompt":"test"}'
```

**Expected sequence:**

1. HTTP 202/200 from promo-api
2. GenAxis receives webhook `PROMO_SCRIPT_STARTED`
3. Polecat pod appears: `kubectl get pods -n bte-gastown`
4. GenAxis receives webhook `PROMO_SCRIPT_COMPLETED` when done

**Health checks:**

```bash
kubectl get pods -n bte-gastown
curl http://promo-api.bte-gastown.svc:8080/healthz   # from inside cluster
curl http://madeye-proxy.bte-gastown.svc:4000/healthz  # from inside cluster
```

---

## 9. Checklist

```
□ Namespace bte-gastown created
□ CI pushed all 4 images to registry
□ secrets.example.yaml applied (MADEYE_API_KEY, GenAxis api-key)
□ Operator deployed into bte-gastown
□ rig.yaml applied
□ madeye-proxy.yaml applied (image, MADEYE_BASE_URL, PROXY_MASTER_KEY, MADEYE_USER_EMAIL)
□ bte-promo-script.yaml applied (promo-api image, AGENT_IMAGE)
□ PROXY_MASTER_KEY matches DefaultProxyMasterKey in app code (or app rebuilt with prod value)
□ Ingress/LB → promo-api:8080
□ Egress to MadEye + GenAxis allowed
□ Smoke test passed
```

---

## 10. Who owns what

| | Infra | App team |
|---|-------|----------|
| K8s secrets, Ingress, network policies | ✓ | |
| Image registry, CI push | ✓ | Dockerfiles + Go code |
| Fill `REPLACE_*` in yaml | ✓ | Provides reference yaml |
| `MADEYE_BASE_URL` per environment | ✓ | |
| Go code, promo pipeline, proxy logic | | ✓ |
| `defaults.go` constants | | ✓ |
| Operator releases | | ✓ (infra deploys) |

---

## 11. Known gaps (do not block deploy)

| Item | Status |
|------|--------|
| S3 upload | Stub — `api/s3.go` returns fake URLs; artifacts stay in pod |
| Ingress manifest | Not in repo — infra creates per environment |
| GenAxis URL override | Optional env `GENAXIS_WEBHOOK_URL` on promo-api if non-prod |

---

## 12. Code reference (for debugging)

| Component | Path in repo |
|-----------|--------------|
| promo-api | `bte-promo-script/api/` |
| madeye-proxy | `bte-promo-script/madeye-proxy/` |
| promo-finish (on polecat) | `bte-promo-script/tools/finish/` |
| Promo pipeline tool | `bte-promo-script/repos/bte-promo-script-repo/` |
| App defaults | `bte-promo-script/api/defaults.go` |

Architecture deep-dive: [INFRA-README.md](../INFRA-README.md)

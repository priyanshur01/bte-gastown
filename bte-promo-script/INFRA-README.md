# BTE Promo Script — Infrastructure & Flow

How a GenAxis request becomes a promo script: who calls whom and where data moves.

---

## Flow

```
GenAxis
  │  POST /v1/promo/generate
  ▼
promo-api (:8080, ClusterIP — Infra exposes via Ingress)
  │  creates Polecat CR
  │  webhook → GenAxis  PROMO_SCRIPT_STARTED
  ▼
gastown-operator → polecat pod
  │
  ├─ workspace-init  copies promo tool → /workspace/promo-tool
  │
  └─ claude (Claude Code)
        ├─ LLM → madeye-proxy (:4000) → MadEye
        └─ invokes promo-finish finish …
              ▼
        promo-finish (orchestrator — Claude only runs this)
              │  POST promo-api …/upload  (stub S3)
              │  POST promo-api …/webhook
              ▼
        promo-api → GenAxis  PROMO_SCRIPT_COMPLETED
```

---

## Services

| Service | In-cluster | Exposed by infra | Caller |
|---------|------------|------------------|--------|
| promo-api | `:8080` | Ingress / LB | GenAxis, promo-finish |
| madeye-proxy | `:4000` | ClusterIP only | Claude Code |
| MadEye | external | egress | madeye-proxy only |

---

## MadEye proxy (our code — no LiteLLM)

Claude Code speaks **Anthropic API**. MadEye speaks **OpenAI API**.  
**`bte-promo-script/madeye-proxy/`** is a small Go service we own that:

1. Accepts `POST /v1/messages` (Anthropic format)
2. Strips trailing assistant prefills (MadEye rejects them)
3. Converts request → OpenAI `chat/completions`
4. Calls MadEye with `MADEYE_API_KEY`
5. Converts response back → Anthropic format (including streaming)

```
Claude Code  ──Anthropic──►  madeye-proxy  ──OpenAI──►  MadEye
              PROXY_MASTER_KEY              MADEYE_API_KEY
```

Polecat env (set by promo-api): `ANTHROPIC_BASE_URL=http://madeye-proxy.gastown-system.svc:4000`, `ANTHROPIC_AUTH_TOKEN` from `api/defaults.go` (`DefaultProxyMasterKey`).

**Two different keys on the LLM path:**

| Key | Who sends it | Who checks it | Real purpose |
|-----|--------------|---------------|--------------|
| `PROXY_MASTER_KEY` | Claude Code as `ANTHROPIC_AUTH_TOKEN` (Bearer) | madeye-proxy | **Gate** — only our polecats may call the proxy |
| `MADEYE_API_KEY` | madeye-proxy as `Authorization: Bearer` | MadEye | **Upstream** — actual LLM billing/access |

`PROXY_MASTER_KEY` is **not** a real Anthropic key and **not** the MadEye key. Claude Code always sends an API key header; we reuse that slot for our proxy password. `PROXY_MASTER_KEY` and `MADEYE_USER_EMAIL` live in `api/defaults.go` (or infra sets them on the madeye-proxy Deployment env) — not in K8s secrets.

---

## Who calls what

| Step | Caller | Callee |
|------|--------|--------|
| Start job | GenAxis | promo-api |
| LLM | Claude Code | madeye-proxy → MadEye |
| Finish | Claude | `promo-finish finish …` |
| Upload + webhook | **promo-finish** | promo-api |
| Done | promo-api | GenAxis |

Claude never calls GenAxis, S3, or MadEye directly.

---

## Secrets (K8s-injected)

Only **real upstream keys** live in Kubernetes secrets. Pods receive them via `secretKeyRef` — not from `.env` at runtime.

| Secret | Key | Env in pod | Used by |
|--------|-----|------------|---------|
| `madeye-proxy-secrets` | `MADEYE_API_KEY` | `MADEYE_API_KEY` | madeye-proxy → MadEye |
| `genaxis-auth` | `api-key` | `GENAXIS_API_KEY` | promo-api → GenAxis webhooks |

**Non-secret config** (`PROXY_MASTER_KEY`, `MADEYE_USER_EMAIL`, in-cluster proxy URL, rig name, etc.) lives in `api/defaults.go` or infra Deployment env. promo-api sets polecat `ANTHROPIC_AUTH_TOKEN` from the same defaults.

**K8s env (not secrets, not `defaults.go`):** `MADEYE_BASE_URL` on the madeye-proxy pod — upstream MadEye **host only** (e.g. `https://madeye-dev.internal.pocketfm.org`). Same name as GenAxis. The proxy appends `/v1/chat/completions` in code. Set in `deploy/madeye-proxy.yaml`.

Infra creates secrets from Vault/CI (GenAxis pattern — see `bte/gen-axis` `secret_manager.py`).

---

## Deploy (infra)

1. Build/push images: `gastown-operator`, `madeye-proxy`, `promo-api`, `polecat-agent`
2. Create K8s secrets: `madeye-proxy-secrets`, `genaxis-auth`
3. Apply `deploy/madeye-proxy.yaml` — registry image, `MADEYE_BASE_URL`, `PROXY_MASTER_KEY`, `MADEYE_USER_EMAIL`
4. Install operator CRDs + deploy operator
5. Apply `deploy/rig.yaml.tpl`
6. Apply `deploy/bte-promo-script.yaml` — registry images; Ingress for GenAxis → promo-api

**Local Docker Desktop testing:** branch `bte-promo-local-test` (deploy scripts, dev-save, NodePort).

---

## Code locations

| Piece | Path |
|-------|------|
| MadEye proxy | `bte-promo-script/madeye-proxy/` |
| promo-api | `bte-promo-script/api/` |
| promo-finish | `bte-promo-script/tools/finish/` |
| Promo tool | `bte-promo-script/repos/bte-promo-script-repo/` |

S3 upload is still a stub (`api/s3.go`). Job outputs stay in the pod unless copied out.

---

## Infra checklist

Manifests under `deploy/` use `REPLACE_REGISTRY/...:TAG` placeholders and `ClusterIP` services.

### Who owns what

| Component | Infra | App team |
|-----------|-------|----------|
| K8s secrets, Ingress, network | Yes | — |
| Image build + push | CI | Dockerfiles + Go code |
| Manifest values (registry, MADEYE_BASE_URL) | Yes | Reference yaml in repo |

### Secrets (K8s — from Vault/CI, GenAxis pattern)

| Secret | Keys | Used by |
|--------|------|---------|
| `madeye-proxy-secrets` | `MADEYE_API_KEY` | madeye-proxy → MadEye |
| `genaxis-auth` | `api-key` | promo-api → GenAxis |

### Manifest fields infra sets

**`deploy/madeye-proxy.yaml`**

| Field | Notes |
|-------|-------|
| `image` | Registry URL + tag |
| `MADEYE_BASE_URL` | Host only per env (dev/qa/prod) |
| `PROXY_MASTER_KEY`, `MADEYE_USER_EMAIL` | From `defaults.go` or per-env |
| Service | `ClusterIP` (already) |

**`deploy/bte-promo-script.yaml`**

| Field | Notes |
|-------|-------|
| `image` | Registry promo-api |
| `AGENT_IMAGE` | Registry polecat-agent (workers pull per job) |
| Service | `ClusterIP` + Ingress for GenAxis |

**Operator** — `make install` + `make deploy IMG=registry/gastown-operator:tag`

**`deploy/rig.yaml.tpl`** — tune `maxPolecats`; rig name from `api/defaults.go`

### Network

| URL | Caller | Notes |
|-----|--------|-------|
| `http://promo-api.gastown-system.svc:8080` | promo-finish | In-cluster |
| `http://madeye-proxy.gastown-system.svc:4000` | Claude Code | In-cluster |
| GenAxis → promo-api | External | Ingress/LB |
| madeye-proxy → MadEye | Egress | `MADEYE_BASE_URL` host |

```
□ Namespaces: gastown-operator-system, gastown-system
□ Image registry + imagePullSecrets
□ CI: push all four images
□ K8s secrets from AWS/Vault
□ Apply madeye-proxy.yaml, operator, rig, bte-promo-script.yaml
□ Ingress for GenAxis → promo-api
□ Smoke test full flow
```

### What infra does not change

| Path | Owner |
|------|-------|
| `tools/finish/`, `repos/bte-promo-script-repo/` | App (baked into polecat-agent) |
| `api/`, `madeye-proxy/` Go code | App |
| Dockerfiles | App builds; infra only needs pull access |
| Operator Go code (`internal/`, `pkg/`) | App release |

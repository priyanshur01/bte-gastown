# BTE Promo Script — Architecture Reference

> **Infra team:** start with **[deploy/HANDOFF-INFRA.md](deploy/HANDOFF-INFRA.md)** — it has the full deploy runbook (flow, services, images, secrets, apply steps, smoke test).

This doc is supplementary context for understanding how the pieces fit together.

---

## Flow

```
GenAxis → promo-api → Polecat pod → Claude → madeye-proxy → MadEye
                              ↓
                        promo-finish → promo-api → GenAxis
```

See the detailed diagram and step table in [HANDOFF-INFRA.md §1](deploy/HANDOFF-INFRA.md#1-end-to-end-flow).

---

## Why madeye-proxy exists

Claude Code uses the Anthropic API format. MadEye uses OpenAI format. Our Go proxy (`bte-promo-script/madeye-proxy/`) translates requests/responses including streaming. No LiteLLM dependency.

---

## Rig CR (`deploy/rig.yaml`)

The Rig tells the Gastown operator where promo workers belong and caps concurrency (`maxPolecats`).

- **Name** `promo-script-tool` must match `DefaultRigName` in `api/defaults.go`
- **`gitURL`** is metadata only — promo polecats use `skipGitInit`; workspace is baked into the polecat-agent image
- Apply as-is; optionally tune `maxPolecats` for capacity

---

## Local testing

Docker Desktop E2E scripts and dev tooling live on branch **`bte-promo-local-test`** — not for production deploy.

---

## App code locations

| Piece | Path |
|-------|------|
| MadEye proxy | `bte-promo-script/madeye-proxy/` |
| promo-api | `bte-promo-script/api/` |
| promo-finish | `bte-promo-script/tools/finish/` |
| Promo pipeline | `bte-promo-script/repos/bte-promo-script-repo/` |
| Defaults / constants | `bte-promo-script/api/defaults.go` |

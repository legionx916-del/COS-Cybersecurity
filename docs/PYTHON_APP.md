# Python ISI service

The bounded inference surface. Nothing here may change system state directly:
it screens a message, drafts with several providers, synthesises, and re-checks
the output against the business constitution.

## Layout

| File | Purpose |
|---|---|
| `app/server.py` | Flask app: `/`, `/health`, `/profiles`, `/chat`, `/setkey` |
| `app/isi.py` | Analytics pre-gate → firewall → parallel debate → synthesis |
| `app/firewall.py` | Constitution loader, policy checks, trace ledger |
| `app/providers.py` | OpenAI / Anthropic / Gemini / local adapters |
| `app/keyvault.py` | AES-256-GCM encrypted key storage |
| `app/constitution_template.json` | Template copied into `business_profiles/` |
| `inference/reasoning_packet.py` | §3 semantic firewall packet compiler |
| `inference/pfvs_kernel.py` | §4 playbook verification |
| `inference/mesh_auth.py` | §6 architect presence verification |
| `tests/identity_harness.py` | §5 identity bounds harness |

## Install

```bash
pip install flask requests cryptography
```

## Run

```bash
./setup_keys_auth.sh          # admin token for /setkey
./setup_keys.sh               # paste provider keys (encrypted at rest)
python3 app/server.py         # http://localhost:8080
```

The Go analytics gateway should be running on `:8082` for pre-model screening;
if it is down the chat still works and the failure is written to the trace ledger.

## Endpoints

| Method | Path | Auth | Notes |
|---|---|---|---|
| GET | `/` | – | Chat page with business profile selector |
| GET | `/health` | – | `{status, providers}`; never returns key material |
| GET | `/profiles` | – | Available `business_profiles/*.json` |
| POST | `/chat` | – | `{message, business}` → `{reply}` |
| POST | `/setkey` | `Authorization: Bearer <admin token>` | `{provider, key}` |

```bash
curl -X POST http://localhost:8080/setkey \
  -H "Authorization: Bearer $(cat keyvault/.admin_token)" \
  -H 'Content-Type: application/json' \
  -d '{"provider":"anthropic","key":"YOUR_KEY"}'
```

## Environment

| Variable | Default | Meaning |
|---|---|---|
| `COS_HOME` | repo root, or `~/COS-Cybersecurity` if present | Where `keyvault/`, `ledger/`, `business_profiles/` live |
| `COS_PORT` | `8080` | Flask port |
| `COS_ANALYTICS_URL` | `http://localhost:8082/evaluate` | Go analytics gateway |
| `COS_LOCAL_ENDPOINT` | `http://localhost:8081/completion` | llama.cpp completion endpoint |
| `COS_OPENAI_MODEL` | `gpt-4o-mini` | Model override |
| `COS_ANTHROPIC_MODEL` | `claude-sonnet-5` | Model override |
| `COS_GEMINI_MODEL` | `gemini-2.0-flash` | Model override |

## Guarantees

- Provider keys are encrypted with a locally generated master key
  (`keyvault/master.key`, mode 600) and never logged or returned by API.
- `list_configured_providers()` reads names only, without decrypting.
- Business identifiers are regex-validated and profile paths are confined with
  `realpath`, so `../` traversal cannot read outside `business_profiles/`.
- Request bodies are capped at 64 KB.
- Every check is appended to `ledger/trace.log` with a UTC timestamp.

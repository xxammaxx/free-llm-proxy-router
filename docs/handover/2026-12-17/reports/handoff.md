# Handoff: Free LLM Proxy Router (LXC 101) — für AppBlueprint

Erstellt: 2026-12-06T11:57:01.990305+00:00 UTC · Aufgabe: "Free LLM Proxy Router auf Proxmox bereitstellen und für AppBlueprint qualifizieren"

## 1. Container & Infrastruktur

| Feld | Wert |
|---|---|
| VMID / Name | **101 / free-llm-router** |
| IP | **192.168.1.20/24** (vmbr0, gw 192.168.1.1) |
| Host | pve (192.168.1.136), Proxmox VE 8.4.19 |
| OS | Debian 13 (trixie), **unprivilegierter** LXC |
| Ressourcen | 1 vCPU · 512 MB RAM · 4 GB Disk · 256 MB Swap |
| Autostart | `onboot: 1` |

## 2. Installierte Version

- **free-llm-proxy-router 0.1.13** (vorher 0.1.6), via `dpkg -i` mit SHA-256-Checksumme gegen die GitHub-Release-Prüfsumme.
- Binärpaket, kein Git-Checkout im Container. Upstream: https://github.com/kaiser-data/free-llm-proxy-router
- Upgrade 0.1.6 → 0.1.13: keine Postinst/Config-Migration; einzige Breaking-Änderung (v0.1.11 non-loopback ohne Auth-Token) ist bereits erfüllt.

## 3. Endpunkte & Auth

| Zweck | URL |
|---|---|
| Haupt-API | `http://192.168.1.20:8080/v1` |
| Health | `http://192.168.1.20:8080/health` |
| Datenschutz-Profil | `http://192.168.1.20:8090/v1` |

**Auth:** `Authorization: Bearer <Proxy-Token>` auf **jedem** Endpunkt (auch /health und /v1/models).
Token in `config.yaml` (`proxy.auth_token`) und QtPass `docvault/proxmox/free-llm-router-proxy-token`. **Kein Token hier.**

**Netz:** nftables erlaubt 8080/8090 nur aus 127.0.0.0/8, 192.168.1.0/24, 100.64.0.0/10.

## 4. Dienste (systemd, alle enabled)

- `free-llm-proxy.service` — Hauptinstanz, Port 8080, Restart=always, TimeoutStopSec=35
- `free-llm-proxy-private.service` — Datenschutz-Profil, Port 8090
- `free-llm-catalog.timer` — täglich 04:30, Persistent=true

## 5. Anbieter-Status

**Aktiv ohne Key (sofort nutzbar):**

| Anbieter | Modelle über /v1/models | Kontingent | Verifiziert |
|---|---|---|---|
| **kilo-gateway** | `kilo-auto/free`, `recursive/flint-v1.1`, `reflection/beam-contributor`, `scaledown/toolcall`, `stealth/glyph-cluster` | 200 req/h pro IP (frei) | chat 200, usage.cost=0 |
| **ovh-ai** | `Olala-v1.0-mini-7A1B`, `Olala-v1.0-summarise`, `Olala-v1.0-translate` | anonym ~1–2 Requests, dann 25-Tage-Sperre | chat 200 (2x), dann erschöpft |

**Aktiv, ohne Key (BLOCKED auf DocVault):** openrouter, groq, gemini, modelscope, hetzner-inference.

**Deaktiviert (Credit/Einmal-Guthaben/gemischt):** mistral, cerebras, github-models, nvidia-nim, cohere, huggingface, zai, cloudflare-workers-ai, u. a.

## 6. Zero-Cost-Modus

- Gemischte Anbieter (ovh-ai, kilo-gateway): `free_detect_field=pricing.prompt`, `free_detect_value="0"` → nur null-preisige Modelle im Katalog.
- Kein kostenpflichtiger Fallback: max_attempts=5, Retry nur 429/5xx, keine Credit-Tier aktiv.
- **Fail-closed:** erschöpft → 503 + Retry-After + X-Proxy-Exhausted=true.

## 7. Unterstützte API-Funktionen

- OpenAI-kompatibel: GET /v1/models, POST /v1/chat/completions
- Streaming (SSE [DONE]) und Nicht-Streaming (JSON)
- Volle messages[]-Historie, Reasoning-Chunks durchgereicht
- Genutztes Modell: Antwort-Body `model` + X-Used-Model-Header (bei Fallback)
- Statusbasierte Fehler (401/403 auth, 402/429 quota, 5xx network)

## 8. AppBlueprint-Kompatibilität

- Protokoll ist **`appblueprint/1`** (nicht /2).
- Client = `GatewayProvider` (src/ai/gateway.ts): nicht-streaming, Bearer-Token, liest /v1/models + /v1/chat/completions, liest model/usage/finish_reason.
- Modell-Pinning: exakte Modell-ID senden; für einen Lauf eine ID fixieren (kein kilo-auto/free-Auto-Routing).
- **CSP-Einschränkung:** gebaute App erlaubt connect-src nur self + 127.0.0.1/localhost → LAN-Router braucht CSP-Anpassung oder Loopback-Proxy; CORS muss App-Origin + Authorization erlauben.
- WEITER: manuelle externe Fortsetzung; API-Schleife synthetisiert die Nachricht.

## 9. Empfohlene Modelle (vollständige Projektgenerierung)

1. google-ai-studio `gemini-4-hydrogen` (1M ctx) — GEMINI_API_KEY
2. modelscope `Qwen/Qwen3.8-27B` (262K ctx) — MODELSCOPE_API_KEY
3. modelscope `deepseek-ai/DeepSeek-V4.1-Flash` (1M ctx) — MODELSCOPE_API_KEY
4. modelscope `zai-org/GLM-5.2`, `Qwen/Qwen4-35B-A3B` — MODELSCOPE_API_KEY
5. zai `glm-4.7-flash` (200K ctx) — ZAI_API_KEY
6. groq `openai/gpt-oss-120b`, `qwen/qwen3.8-27b` — GROQ_API_KEY

Sofort nutzbar (keyless): `reflection/beam-contributor` (1M ctx) via kilo-gateway.

## 10. Key-Wiederherstellung (BLOCKED — manuell)

1. QtPass entsperren (DocVault, GPG-Passphrase).
2. Keys aus `docvault/infra` (bzw. Besitzer) entnehmen.
3. In `/etc/free-llm-proxy-router/proxy.env` eintragen (GROQ_API_KEY, GEMINI_API_KEY, OPENROUTER_API_KEY, MODELSCOPE_API_KEY, HETZNER_INFERENCE_API_KEY).
4. `systemctl restart free-llm-proxy free-llm-proxy-private`
5. `systemctl start free-llm-catalog.service`
6. Prüfen: `curl -H "Authorization: Bearer <Token>" http://127.0.0.1:8080/v1/models`

## 11. Betrieb & Wiederherstellung

```bash
pct status 101; pct exec 101 -- systemctl status free-llm-proxy free-llm-proxy-private free-llm-catalog.timer
pct exec 101 -- journalctl -u free-llm-proxy -f
pct exec 101 -- systemctl start free-llm-catalog.service   # Katalog sofort aktualisieren
```

Config: `/etc/free-llm-proxy-router/` · Zustand: `/var/lib/free-llm-proxy-router/.free-llm-proxy-router/`

## 12. Testergebnisse

| Test | Ergebnis |
|---|---|
| Health (mit/ohne Token) | PASS (200 / 401) |
| /v1/models | PASS (200, 108 Einträge: 17 Aliase + 91 Modelle) |
| Chat keyless (Kilo) | PASS (200) |
| Chat keyless (OVH) | PASS, dann Kontingent erschöpft |
| Streaming | PASS (SSE [DONE]) |
| Failover/Exhaustion | PASS 11/11 |
| Neustart + Autostart | PASS |
| Upgrade 0.1.6→0.1.13 | PASS |

## 13. Bekannte Einschränkungen

- Anbieter-Keys BLOCKED (DocVault, GPG-Passphrase).
- OVH anonym = ~1 Request, dann 25-Tage-Sperre.
- kilo-auto/free wählt pro Request → für Pinning `reflection/beam-contributor` verwenden.
- Datenschutz-Profil (8090) derzeit ohne funktionierenden Anbieter (fail-closed).

## 14. Anlagen

- research/upstream.json, research/free-providers.json, appblueprint.json, reports/handoff.json

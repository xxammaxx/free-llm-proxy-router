# free-llm-proxy-router - lokale Installation (LXC 101)

Stand: 2026-11-16, Paketversion 0.1.6, Debian 13.6, unprivilegierter LXC auf pve (192.168.1.136).

## Endpunkte

| Zweck | URL | Auth |
|---|---|---|
| Zentrale OpenAI-kompatible API (alle freigegebenen Gratis-Anbieter) | `http://192.168.1.20:8080/v1` | `Authorization: Bearer <Proxy-Token>` |
| Datenschutz-Profil fuer private Repositories | `http://192.168.1.20:8090/v1` | derselbe Token |
| Health | `http://192.168.1.20:8080/health` | Token erforderlich |

Der Token liegt in QtPass unter `docvault/proxmox/free-llm-proxy-router-proxy-token`.
Client-Konfiguration: `OPENAI_BASE_URL=http://192.168.1.20:8080/v1`, `OPENAI_API_KEY=<Proxy-Token>`.

## Dateien

| Pfad | Inhalt |
|---|---|
| `/etc/free-llm-proxy-router/config.yaml` | Hauptkonfiguration (0640 root:free-llm) |
| `/etc/free-llm-proxy-router/config-private.yaml` | generiertes Datenschutz-Profil |
| `/etc/free-llm-proxy-router/proxy.env` | API-Keys der Anbieter (0640 root:free-llm) |
| `/etc/free-llm-proxy-router/provider-policy.json` | Kontingente, Reset, Datenschutz je Anbieter |
| `/var/lib/free-llm-proxy-router/.free-llm-proxy-router/` | `catalog.json`, `usage.json`, `reliability.json` |
| `/var/lib/free-llm-proxy-router/catalog-history/` | Katalog-Snapshots, Diffs, `history.log` |
| `/var/lib/free-llm-proxy-router/reports/` | `catalog-report.json` / `.md` |
| `/etc/nftables.conf` | Zugriff nur aus 192.168.1.0/24, 100.64.0.0/10, loopback |

## Dienste

```bash
systemctl status free-llm-proxy free-llm-proxy-private free-llm-catalog.timer
journalctl -u free-llm-proxy -f
```

- `free-llm-proxy.service` - Hauptinstanz, Port 8080, Autostart, Restart=always
- `free-llm-proxy-private.service` - Datenschutz-Profil, Port 8090
- `free-llm-catalog.timer` - taeglich 04:30 + Streuung, `Persistent=true`
- `nftables.service` - Zugriffsbeschraenkung

## API-Keys hinterlegen

1. Key besorgen (siehe Liste unten).
2. Zeile in `/etc/free-llm-proxy-router/proxy.env` fuellen, z. B. `GROQ_API_KEY=gsk_...`.
3. `systemctl restart free-llm-proxy free-llm-proxy-private`
4. `systemctl start free-llm-catalog.service` (Katalog neu scannen)
5. Pruefen: `curl -H "Authorization: Bearer <Token>" http://127.0.0.1:8080/v1/models`

Ohne Key wird ein Anbieter uebersprungen; es gibt keinen kostenpflichtigen Fallback.

## Datenschutz-Regel

`config-private.yaml` aktiviert ausschliesslich Anbieter, deren offizielle Dokumentation
kein Training mit API-Eingaben/Ausgaben belegt (aktuell: Groq, Cerebras, GitHub Models,
Hugging Face; lokale Anbieter nur wenn ein Server lauscht). Private Repositories nur gegen
Port 8090 verwenden. Ist kein solcher Key gesetzt, antwortet 8090 mit 503 - fail closed.

## Wartung

```bash
# Katalog + Diff + Bericht sofort aktualisieren
systemctl start free-llm-catalog.service
# letzte Aenderungen
cat /var/lib/free-llm-proxy-router/catalog-history/history.log
# Bericht
less /var/lib/free-llm-proxy-router/reports/catalog-report.md
```

## Anbieter-Kontingente (Kurzfassung)

| Anbieter | Kategorie | Gratis-Kontingent | Reset | Key |
|---|---|---|---|---|
| Groq | dauerhaft | pro Modell, grosszuegig (z. B. 14.400/Tag) | Header/taeglich | https://console.groq.com/keys |
| Google AI Studio | dauerhaft | RPM/TPM/RPD je Modell | 00:00 PT | https://aistudio.google.com/app/apikey |
| OpenRouter | dauerhaft | nur Modelle mit Preis 0 (`:free`) | anbieterabhaengig | https://openrouter.ai/settings/keys |
| ModelScope | dauerhaft | 500/Tag je Modell, 2.000/Tag gesamt | taeglich | https://modelscope.cn |
| Hetzner Inference | begrenzt/experimentell | 10 Req + 4M In / 100K Out pro 60 s | rollierend | https://console.hetzner.cloud |
| Mistral (deaktiviert) | dauerhaft | Free-Plan | monatlich | https://console.mistral.ai/api-keys |
| Cerebras (deaktiviert) | Einmal-Guthaben | 5 USD, 30 Tage | Ablauf | https://cloud.cerebras.ai |
| Hugging Face (deaktiviert) | dauerhaft | 300 Aufrufe/Stunde | stuendlich | https://huggingface.co/settings/tokens |
| GitHub Models (deaktiviert) | dauerhaft | RPM/RPD gestaffelt | taeglich | https://github.com/settings/tokens |
| NVIDIA NIM (deaktiviert) | Einmal-Guthaben | endliche Credits | kein Recharging | https://build.nvidia.com |
| Cohere (deaktiviert) | dauerhaft | 1.000/Monat, nicht kommerziell | monatlich | https://dashboard.cohere.com/api-keys |

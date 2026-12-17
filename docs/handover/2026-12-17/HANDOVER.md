# Übergabe 2026-12-17: Free-LLM-Router – Projektfund, Ausgangslage, Artefakte

Diese Datei dokumentiert die Bestandsaufnahme der übergebenden Sitzung
(Prime Agent Session `01a28482-52e0-74dd-b141-8c95367b6860`) bevor der
vollständige Arbeitsauftrag an eine neue, eigenständige Agentensitzung im
Projektverzeichnis übergeben wurde.

## 1. Gefundenes Projekt

| Feld | Wert |
|---|---|
| Kanonisches Upstream-Repository | https://github.com/kaiser-data/free-llm-proxy-router (MIT, Go) |
| Arbeits-Fork (Schreibrechte) | https://github.com/xxammaxx/free-llm-proxy-router |
| Lokaler Projektpfad | `/home/xxammaxx/Schreibtisch/Entwiklungsumgebung/free-llm-proxy-router` |
| Checkout-Basis | `main` = `312bdd9e16399ec8b5b5c247d77668a4a41c3b54` (2026-12-17) |
| Letztes Upstream-Release | `v0.1.18` (2026-12-13) |
| Remotes | `origin` = Fork `xxammaxx/free-llm-proxy-router`, `upstream` = `kaiser-data/free-llm-proxy-router` |
| Handover-Branch | `handover/2026-12-17-project-discovery` (enthält diese Datei + importierte Artefakte) |

Begründung: Das ist der einzige Router, der tatsächlich betrieben wird
(LXC 101 `free-llm-router`), und die Upstream-Quelle des dort installierten
Pakets `free-llm-proxy-router`. Es gab vor dem 2026-12-17 **keinen lokalen
Quellcode-Checkout**: der Ordner
`~/Schreibtisch/Entwiklungsumgebung/free-llm-proxy-router` war seit
2026-11-16 leer, und eine Suche über `~/` (inkl. versteckter Verzeichnisse),
Git-Repos, Docker, Proxmox-Container, frühere Agentensitzungen und
GitHub-Organisationen fand keine weitere Projektkopie.

Weitere gefundene, aber nicht als Projektkopie geeignete Kandidaten:
`nejib1/Free-LLM` (Provider-Liste + Router, kein lokaler Bezug),
LiteLLM-Installation in `~/.local/lib/python3.12/site-packages/litellm`
(1.82.6, ohne Projektkonfiguration), AppBlueprint-Branch
`feature/free-llm-router-provider` (Consumer-Integration, nicht der Router).

## 2. Vorhandenes Deployment (Proxmox)

| Feld | Wert (Stand Handoff 2026-12-06, per SSH geprüft am 2026-12-17) |
|---|---|
| Host | `pve` 192.168.1.136, Proxmox VE 8.4.19 (SSH `root@192.168.1.136`, Key) |
| Container | LXC 101 `free-llm-router`, 192.168.1.20/24, Debian 13 (trixie), unprivileged, 1 vCPU, 512 MB RAM, 4 GB Disk, onboot=1 |
| Installiert | `free-llm-proxy-router` **0.1.13** per `dpkg -i` (kein Git-Checkout im Container) |
| Endpunkte | `http://192.168.1.20:8080/v1` (main), `http://192.168.1.20:8090/v1` (privacy profile), `/health` |
| Auth | Bearer-Token auf allen Endpunkten (auch /health, /v1/models). Token in `/root/.flr_token`, `/etc/.../config.yaml`, lokal in QtPass `docvault/proxmox/free-llm-proxy-router-proxy-token` (GPG-passphrasegeschützt). **Kein Token in diesem Repo.** |
| Dienste | `free-llm-proxy.service`, `free-llm-proxy-private.service`, `free-llm-catalog.timer` (täglich 04:30) |
| Config | `/etc/free-llm-proxy-router/{config.yaml,config-private.yaml,proxy.env,provider-policy.json}` |
| State | `/var/lib/free-llm-proxy-router(.private)/.free-llm-proxy-router/` + `catalog-history/` + `reports/` |
| Netz | nftables: 8080/8090 nur 127.0.0.0/8, 192.168.1.0/24, 100.64.0.0/10 |

Bekannter Provider-Stand (Handoff 2026-12-06):
- keyless aktiv: `kilo-gateway` (200 req/h pro IP; o. a. `kilo-auto/free`,
  `reflection/beam-contributor`, `recursive/flint-v1.1`, `scaledown/toolcall`,
  `stealth/glyph-cluster`) und `ovh-ai` (anonym ~1–2 Requests, danach
  25-Tage-Sperre).
- Key-Anbieter `openrouter`, `groq`, `gemini`, `modelscope`, `hetzner-inference`:
  BLOCKED, weil Keys im DocVault liegen (GPG-Passphrase, kein non-interaktives
  Entsperren) → Benutzeraktion nötig.
- deaktiviert: u. a. mistral, cerebras, github-models, nvidia-nim, cohere,
  huggingface, zai, cloudflare-workers-ai.
- Container 0.1.13 liegt 5 Releases hinter Upstream 0.1.18.

## 3. Importierte bestehende Artefakte (unverändert übernommen)

| Pfad hier | Original |
|---|---|
| `research/free-providers.{json,md}` | `~/free-llm-router-maintainer/research/` (Recherche 2026-12-06: 15 Provider, 66 Modelle, 77 Quellen) |
| `research/upstream.json` | `~/free-llm-router-maintainer/research/` (Upgrade-/Config-Analyse 0.1.6→0.1.13) |
| `reports/handoff.{json,md}` | `~/free-llm-router-maintainer/reports/` (Deployment-Handoff LXC 101) |
| `deploy/*` | `~/Schreibtisch/flr-deploy/` (Skripte, systemd-Units, `provider-policy.json`, `mock_upstream.py`; keine Secrets) |
| `appblueprint.json` | `~/free-llm-router-maintainer/appblueprint.json` (AppBlueprint-Provider-Architekturanalyse) |

Die Originale sind unangetastet. Zusätzlich vorhanden:
- `~/.free-llm-proxy-router/{usage.json,reliability.json}` (lokale Kopie Runtime-State 2026-12-06)
- `~/free-llm-router-maintainer/appblueprint-clone/` mit Branch
  `feature/free-llm-router-provider` (AppBlueprint-Integration)
- Der o. g. 106-Provider-Deep-Research-Bericht vom 2026-12-17 wurde lokal
  **nicht gefunden** (keine JSON/CSV-Dateien; Suche über `~/`, `/tmp`,
  Prime-/Codex-/Gemini-/Orca-Sitzungen). Kandidatenliste aus dem Auftrag
  plus aktuelle Internetrecherche muss die neue Sitzung rekonstruieren.

## 4. Harness, Zugänge, Werkzeuge

- Aktueller Harness: **Prime Agent**; Übergabe erfolgte per
  `rlm.create_session(prompt=<vollständiger Auftrag>, cwd=<Projektpfad>)`
  (neue eigenständige Depth-0-Sitzung).
- `gh` CLI authentifiziert als `xxammaxx` (Scopes u. a. `repo`, `workflow`);
  Fork angelegt und als `origin` konfiguriert.
- Proxmox: `ssh root@192.168.1.136 'pct exec 101 -- ...'` funktioniert
  (BatchMode). LXC 101 läuft.
- Go: `/usr/bin/go` ist **go1.18 (gccgo)** – zu alt für `go.mod` (Go 1.25+).
  `~/sdk/go1.24.1` vorhanden; Toolchain für Builds/Tests prüfen
  (`GOTOOLCHAIN=auto` bzw. neues Go installieren).
- Node v24.14.0, Python 3.12 vorhanden.
- QtPass/DocVault: passphrasegeschützt → Provider-Keys nur nach
  Benutzeraktion verfügbar.

## 5. Hinweise für die neue Sitzung

- Zuerst: `pwd`/Git-Status prüfen, diese Datei und `README.md`/`go.mod`
  lesen. Der vollständige Arbeitsauftrag wurde als erste Nachricht
  übergeben (Abschnitte 0–20 inkl. Abnahmekriterien).
- Keine Secrets (Proxy-Token, API-Keys, Passwörter) in Dateien, Commits,
  Reports, Logs oder Agentennachrichten ausgeben.
- Vorhandene Architektur nutzen und erweitern statt neu bauen
  (Failover, Rate-Limit-Tracker, Reliability, Scanner, Strategies,
  Zero-Cost-Felder existieren bereits in `pkg/`).
- 106-Provider-Liste, Referenzmodell „GPT-5.6 Luna“, Benchmark,
  Freigabestatus, Provenance, Web-UI, Harness-Integrationen, Deployment
  und GitHub-Ablauf sind noch offen.


## 6. Übergebene neue Agentensitzung (verifiziert)

| Feld | Wert |
|---|---|
| Session-Name | `free-llm-router` |
| Session-ID | `01a2848d-9821-7120-86a4-55ce2c87da25` |
| Aktive Instanz-ID | `a759633a7cd7` |
| cwd (verifiziert) | `/home/xxammaxx/Schreibtisch/Entwiklungsumgebung/free-llm-proxy-router` |
| Erstellung | `rlm.create_session(prompt=<vollständiger Arbeitsauftrag>, cwd=<Projektpfad>)` |
| Prompt-Prüfung | erste User-Nachricht der neuen Sitzung = vollständiger Auftrag (22.768 Zeichen), exakt geprüft |
| Status bei Übergabe | `running`; liest Repo-Dateien, prüft Go-Toolchain und recherchiert Referenzmodell |

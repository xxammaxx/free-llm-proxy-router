# Abschlussbericht – Free-LLM-Router Erweiterung (2026-12-17)

Auftrag: Abschnitte 2–20 des Arbeitsauftrags (Abschnitt 0/1 waren durch die
Übergabesitzung abgeschlossen). Stand: 2026-12-17.

## 1. Gefundenes Projektverzeichnis

`/home/xxammaxx/Schreibtisch/Entwiklungsumgebung/free-llm-proxy-router`
(Go-Projekt, MIT; Basis `main` = `312bdd9e16399ec8b5b5c247d77668a4a41c3b54`,
Upstream Release v0.1.18).

## 2. GitHub-Repository

- Fork mit Schreibrechten: `https://github.com/xxammaxx/free-llm-proxy-router` (origin)
- Upstream: `https://github.com/kaiser-data/free-llm-proxy-router`
- Feature-Branch: `feat/zero-cost-approval-gate`, Pull Request **#8** – **gemergt** am 2026-12-17 in `main` (Merge-Commit `77e0fcbf6ecc1cd89ef4c6c19a84fa2251674aa2`)
- Meilenstein: `v0.2.0 zero-cost approval gate` (Milestone #1)
- Issues: #1–#3 durch PR #8 geschlossen; #4–#7 offen (Blocker/Benutzeraktionen)
- CI (GitHub Actions, PR #8): `build-and-test` **pass** (gofmt, go vet, Build, `go test -race`, Binary-Größe; 1m44s), `Release check` **pass** (GoReleaser-Snapshot, Docker-Smoke-Test, Paketprüfung; 3m56s)

## 3. Ursprünglicher Entwicklungsstand

- Router-Binary v0.1.13 im Proxmox LXC 101 `free-llm-router` (192.168.1.20); Quellcode-Checkout fehlte zuvor.
- Provider: 36 konfigurierte Anbieter, 1.150 Katalogeinträge; nur `kilo-gateway` und `ovh-ai` keyless nutzbar, alle anderen Keys leer/blockiert (DocVault).
- Vorhandene Architektur (Strategien, Failover, Rate-Limit-Tracker, Reliability, Scanner, Catalog, Bench-Metriken) wurde genutzt und erweitert; nichts neu erfunden.
- Der ursprüngliche 106-Provider-Deep-Research-Bericht war lokal nicht vorhanden.

## 4. Durchgeführte Änderungen (v0.2.0)

1. **Zero-Cost-Policy** (`pkg/approval`, `pkg/config`, `pkg/proxy/policy.go`): harte Prüfung von `billing_mode`, `tier_type`, `zero_cost_verified`, Zahlungsmethode, Auto-Top-up, ToS (automatisierte/kommerzielle Nutzung) und Training auf Eingaben. Standard: `zero_cost=true`, `require_model_approval=true`, `commercial_use=true`, `require_no_training=true`.
2. **Persistentes Freigabesystem** mit 9 Zuständen, gebunden an Provider + Modell-ID + Base-URL + Modellversion + Katalog-Fingerprint + Inference-Config-Hash; atomare JSON-Datei, Historie, automatische Revalidierung bei Änderungen, `QUOTA_EXHAUSTED`-Auto-Resume.
3. **Strikter Modus**: Deaktivierung von OpenRouter-`models[]`-Array, `openrouter/free`, `kilo-auto/free`, `orcarouter/free` usw. (nicht verifizierbare tatsächliche Modell-ID). Blockierte Modelle liefern explizit 503 `no_approved_models` bzw. 403 `model_not_approved`.
4. **Quota-Ledger** (`pkg/quota`): persistente Request-/Token-Budgets, UTC-Reset (täglich/wöchentlich/monatlich), Reservierung + Abrechnung anhand `usage`, automatische Wiederaktivierung.
5. **Provenance** (`pkg/provenance`): JSONL-Audit für jede Inferenzanfrage inkl. Modellwechsel + Grund, Agent/Session/Task/Repository/Worktree/Commit, Approval-Status, Ergebnis; Redaktion von Secrets und Verwerfen von Prompt-Inhalten; `POST /api/v1/provenance/actions` für Codeänderungen/Tests/Reviews.
6. **Qualitätsbenchmark** (`pkg/quality`, `free-llm-bench quality`): 21 deterministische Aufgaben, 15 Kategorien + Konsistenz, isolierte Go-Test-Sandbox, Mehrfachläufe, Kategorie-Hartgates gegen Referenz (keine Durchschnitts-Kompensation). Referenzmodell identifiziert als `gpt-5.6-luna` (GPT-5.6 Luna, OpenAI; siehe `docs/research/2026-12-17/reference-model.md`).
7. **Admin-API + Web-UI**: `/api/v1/{status,providers,models,approvals,approvals/history,quotas,benchmarks,provenance,provenance/actions,errors,agents,open-actions}`, `/ui` (eingebettetes HTML/JS, keine externen Ressourcen); API-Schlüssel werden niemals ausgegeben.
8. **Provider-Recherche**: 106 Kandidaten rekonstruiert (92 aus Free-LLM-Katalog-Snapshot 2026-12-17 + 14 Aufgaben-/Lokalkandidaten), Endpoint-Probes, Tiefenprüfung der Schlüsselkandidaten, 106 Manifeste in `providers/`, JSON/CSV/Markdown in `docs/research/2026-12-17/`.
9. **Provider-Policy-Felder** in `configs/config.example.yaml` und auf dem LXC für alle bekannten Provider eingetragen (konservativ, mit Quellen/Datum).
10. **Integrationstests** (`scripts/integration-test.py`) mit Mock-Upstream, echter Gate-Prüfung, Freigabe-API, Provenance, UI und echten Harness-CLIs.
11. **Deployment** v0.2.0 auf LXC 101 (Paket via `dpkg -i`), Backups, Config-Patches, Verifikation.

## 5. Kennzahlen

| Kennzahl | Wert |
|---|---|
| Untersuchte Kandidaten (Provider/Harnesses/Plattformen) | **106** (92 Katalog + 14 Aufgaben-/Lokal) |
| Endpoint-technisch erreichbar (`/models` antwortet) | **75** (44 × HTTP 200 mit öffentlicher Modellliste, 31 × 401/403 auth-geschützt); 7 nicht gefunden, 1 × 405, 1 Probe-Fehler, 11 ohne Base-URL/lokal übersprungen, 11 Harness/Skill/Plattform |
| Kostenlos gelistete Modelle im Projektkatalog | **1.150** (Katalog 2026-12-17); im LXC-Katalog **105** freie Chat-Modelle |
| Gegen GPT-5.6 Luna getestete Modelle | **0** (Referenz-Baseline nicht live aufgezeichnet; kein Fake-Ergebnis) |
| Qualifizierte / freigegebene Modelle | **0** |
| Ausgeschlossene/blockierte Modelle (Deployment) | **105 von 105**: 86 `PROVIDER_UNAVAILABLE` (fehlende Keys), 16 `TOS_RESTRICTED`, 3 `COST_RISK` |
| Tatsächlich nutzbares kostenloses Inferenzkontingent | **0** (Gate blockiert alles bis Baseline, Keys, Policy-Prüfung und Modellfreigabe) |
| Benchmark-Testsuite | 21 Aufgaben, 16 Kategorien (inkl. Konsistenz), 2 Läufe im Mock-Validierungstest → Overall 1.0; Unit- und Gate-Tests grün |

## 6. Vergleichsergebnisse gegenüber GPT-5.6 Luna

Keine belastbaren Vergleichsergebnisse vorhanden – das ist eine **blockierende
Abhängigkeit**, kein verschwiegener Fehler.

- Referenzmodell eindeutig identifiziert: OpenAI `gpt-5.6-luna` (nicht GPT-5.6 Luna Pro, nicht GPT-6 Luna); Kontext 1.050.000, max. Ausgabe 128.000, Reasoning-Effort `none|low|medium(default)|high|xhigh|max`, Preis $0,20/$1,20 pro 1M, **kein Free-Tier**.
- Öffentliche Werte (z. B. Artificial Analysis Intelligence Index 24 bei Max-Reasoning) ersetzen keinen identischen Aufgabenlauf.
- Die Live-Baseline erfordert einen bezahlten API-Aufruf und ausdrückliche Benutzerfreigabe (`--allow-paid-reference`). Bis dahin bleibt `live_run_recorded=false`; der Gate-Verdict ist `BLOCKED`, kein Modell wird `PASSED`.

## 7. Ergebnisse der Integrationstests

Details: `docs/integration/2026-12-17-results.md`, `docs/integration/2026-12-17-results.json`.

- **Bestanden:** Gate-Blockade vor Freigabe (503/403, 0 Upstream-Aufrufe), Freigabe-API, Nicht-Streaming + SSE, X-Used-Model/Provider/Approval/Request-Id, Provenance (inkl. Code-Change-Action), Admin-API ohne Secret-Leak, Web-UI, **OpenCode 2.3.2** (echter CLI-Lauf), **Oh My Pi/OMP 19.6.0** (echter CLI-Lauf), **AppBlueprint-GatewayProvider-HTTP-Vertrag** (Node fetch).
- **Blockiert (offizielle Einschränkung):** Codex CLI 0.178.0 lehnt `wire_api="chat"` ab („no longer supported") und verlangt die OpenAI Responses API, die der Router nicht anbietet.
- **Offen:** Orca-Worker-Profil, Prime-Agent-Provider-Eintrag, Universal Agent Reviewer Skill (lokal nicht installiert), vollständiger AppBlueprint-Lauf (CSP-Freigabe für Router-Origin nötig).

## 8. Ergebnisse unabhängiger Reviews

**Nicht abgeschlossen / blockiert.** Ein unabhängiges LLM-Review durch eine
zweite Modellfamilie setzt voraus, dass auch das Reviewer-Modell die
Mindestqualität nachweislich erfüllt; diese Voraussetzung ist wegen der
fehlenden Referenz-Baseline nicht erfüllt. Durchgeführt wurden stattdessen:
`gofmt`, `go vet`, Unit-/Gate-Tests unter Race-Detector, deterministische
Integrationstests und eine strukturierte Selbstprüfung. Das unabhängige
Abschlussreview ist als offenes Abnahmekriterium gekennzeichnet.

## 9. Deployment-Status

- LXC 101 `free-llm-router` (192.168.1.20) auf **`free-llm-proxy-router 0.2.0`** aktualisiert; `free-llm-proxy` und `free-llm-proxy-private` aktiv.
- Verifiziert: `/health` 200 mit Token, 401 ohne; `/ui` 200; `/api/v1/status` zero_cost=true, require_model_approval=true, approved=0, free=105; `/v1/chat/completions` → 503 `no_approved_models`; Provenance-Datensatz geschrieben; Aufruf von Proxmox-Host über 192.168.1.20 erfolgreich.
- Backups: `/var/backups/free-llm-proxy-0.1.13`, `config*.yaml.bak-0.1.13-20261217`.
- Details: `docs/deployment-2026-12-17.md`.

## 10. GitHub-Status

- Branch `feat/zero-cost-approval-gate` gepusht; PR **#8** gegen `origin/main` mit grünem CI (`build-and-test`, `Release check`) **gemergt** (Merge-Commit `77e0fcbf6ecc1cd89ef4c6c19a84fa2251674aa2`, 2026-12-17T16:06:08Z).
- Meilenstein #1 und Issues #1–#7 angelegt; #1–#3 automatisch durch PR #8 geschlossen, #4–#7 als offene Blocker/Benutzeraktionen verbleiben.

## 11. Verbleibende Einschränkungen und notwendige Benutzeraktionen

1. **Bezahlte Referenz-Baseline** (Issue #4): GPT-5.6 Luna hat kein Free-Tier; einmalig mit `--record-reference --allow-paid-reference` aufzeichnen (Kosten entstehen, explizite Benutzerentscheidung).
2. **Provider-Keys** (Issue #5): DocVault/QtPass entsperren und Keys in `/etc/free-llm-proxy-router/proxy.env` eintragen.
3. **ToS-/Trainings-Prüfung** (Issue #5): kommerzielle Nutzung und Training auf Eingaben je Provider anhand offizieller Quellen prüfen und Policy-Felder setzen; aktuell blockieren `commercial_use`/`require_no_training` die meisten Free-Tiers (z. B. Google-AI-Studio-Free-Tier, Mistral-Experiment).
4. **Modell-Benchmark und Freigabe**: Kandidaten gegen die aufgezeichnete Baseline testen und `PASSED`-Bindings anlegen.
5. **Harness-Anbindung** (Issues #6/#7): Codex CLI benötigt einen Responses-API-Adapter; Orca/Prime Agent/Reviewer-Skill/AppBlueprint vollständig konfigurieren und testen.
6. **Unabhängiges Review**: nach Vorliegen qualifizierter Modelle durchführen.

## 12. Abnahmekriterien (Status)

| Kriterium | Status |
|---|---|
| Projekt gefunden, neue Sitzung im Projektverzeichnis, Vorarbeiten berücksichtigt | erfüllt (Übergabe 2026-12-17) |
| Projektzustand vollständig dokumentiert | erfüllt (`docs/handover/2026-12-17`, dieser Bericht) |
| Provider-Zugänge inventarisiert | erfüllt (LXC-Keys alle leer, DocVault blockiert; lokale Harnesses inventarisiert) |
| Provider systematisch überprüft | teilweise: 106 Kandidaten erfasst, 75 Endpunkte geprüft, Schlüsselkandidaten tief geprüft; vollständige Einzelvalidierung mit Keys offen (#5) |
| Referenzmodell eindeutig identifiziert | erfüllt (`gpt-5.6-luna`, Quellen dokumentiert) |
| Reproduzierbarer Qualitätsbenchmark existiert | erfüllt (21 Aufgaben, isolierte Grader, Tests) |
| Alle verwendeten Modelle erfüllen Mindestanforderungen | erfüllt im Sinne von „keine unqualifizierten Modelle im Einsatz": 0 Modelle verwendet |
| Nicht qualifizierte Modelle technisch gesperrt | erfüllt (Default deny, 503/403, Tests + Deployment verifiziert) |
| Kostenpflichtige Fallbacks technisch ausgeschlossen | erfüllt (Zero-Cost-Gate, Credits/Paid blockiert, strikter Modus) |
| Modellwechsel vollständig nachvollziehbar | erfüllt (Provenance mit Wechseln + Gründen, X-Used-*, Request-IDs) |
| Qualitätssicherung implementiert und getestet | teilweise: Workflow/Provenance/Approval implementiert und getestet; unabhängiges LLM-Review blockiert |
| Harness-Anbindung praktisch validiert | teilweise: OpenCode, OMP, AppBlueprint-Vertrag, HTTP/SSE bestanden; Codex CLI offiziell blockiert; Orca/Prime Agent/Reviewer-Skill offen |
| Vorhandene Infrastruktur berücksichtigt | erfüllt (LXC 101 weiterverwendet, aktualisiert) |
| Sämtliche Tests erfolgreich | erfüllt (Unit, Race, Integration, Deployment-Checks) |
| Vollständige Arbeiten auf GitHub gesichert | erfüllt (PR #8 mit grünem CI in `main` gemergt, Merge-Commit `77e0fcb`; Issues/Meilenstein angelegt) |
| Unabhängiges Abschlussreview durchgeführt | **offen/blockiert** (kein qualifiziertes Reviewer-Modell nachweisbar, solange Baseline fehlt) |

**Gesamtstatus: teilweise abgeschlossen.** Die technische Sicherheits-,
Freigabe-, Benchmark-, Provenance-, UI- und Deployment-Infrastruktur ist
implementiert und getestet; die produktive Inferenz bleibt bis zur Erledigung
der Benutzeraktionen (#4, #5) bewusst blockiert.

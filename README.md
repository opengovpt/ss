# ss

Zero-dependency Go library (`github.com/opengovpt/ss`) and local human-in-the-loop server (`ssd`) for Portugal's **Segurança Social Direta PSi** REST APIs:

- **EEAOC — Simplificação do Ciclo Contributivo** (Decreto-Lei n.º 127/2025): avisos, valores apurados anuais/mensais/por trabalhador, alertas, envio de remunerações v2 (`EEAO-O158`), e confirmação mensal da obrigação contributiva (`EEAO-O173`).
- **CI — Conta Corrente e Pagamentos**: lista de valores a pagamento (`CI-O148`), consulta de documentos de pagamento com referências Multibanco/IBAN (`CI-O082`), comprovativos de pagamento (`CI-O080`), pedido de emissão (`CI-O084`), e cancelamento (`CI-O081`).
- **QLF — Vínculos e Remunerações Permanentes**: comunicação de vínculos (`QLF-O1051`), consulta e atualização de remunerações permanentes (`QLF-O1081`, `QLF-O1083`).
- **ASCD — Declaração de Situação Contributiva** (`ASCD-O113`).

> **Independent project.** `ss` and `ssd` are open-source community tools with no affiliation with the Instituto da Segurança Social, I.P.

## Go library

```bash
go get github.com/opengovpt/ss@latest
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/opengovpt/ss"
)

func main() {
	if err := ss.ValidateNISS("20000073112"); err != nil {
		log.Fatal(err)
	}
	client, err := ss.NewClient(ss.Config{
		Env:      ss.EnvQuality, // or ss.EnvProd
		NISS:     "20000073112",
		Password: "your-ssd-password",
	})
	if err != nil {
		log.Fatal(err)
	}
	mensal, err := client.ValoresApuradosMensal(context.Background(), "20000073112", "202601")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Obrigação %s: %.2f EUR\n", mensal.AnoMes, mensal.TotalObrigacao)
}
```

## On your own computer

`ssd` runs locally on `127.0.0.1`, holds your Segurança Social Direta credentials strictly in memory (never on disk, never in logs), and requires explicit human review and approval in your browser before transmitting any mutating or certificate-issuing request (remunerations, obligation confirmation, payment document issuance/cancellation, worker admission, or ASCD-O113 declaration request) to Segurança Social.

When `ssd app` runs, it writes a `0600` local discovery file (`app.json`, containing only the loopback MCP URL and read/prepare-only reader token — never Segurança Social credentials and never the approver token) under your user config directory so `ssd mcp` can attach automatically, and deletes it on clean shutdown.

### Download a prebuilt binary (no Go required)

Download the archive for your operating system from the [latest `ssd` release](https://github.com/opengovpt/ss/releases/latest):

- **Windows (x64):** `ssd-windows-amd64.exe`
- **macOS (Apple Silicon):** `ssd-macos-arm64.tar.gz`
- **macOS (Intel):** `ssd-macos-amd64.tar.gz`
- **Linux (x64):** `ssd-linux-amd64.tar.gz`

Verify the download against `SHA256SUMS`, then run:

```bash
# Try locally with the built-in Segurança Social PSi simulator (no SSD account needed):
ssd fake --addr 127.0.0.1:8081 &
ssd app --psi http://127.0.0.1:8081

# Connect to Segurança Social PSi Quality (extwww.seg-social.pt):
ssd app --env quality

# Connect to Segurança Social PSi Production (app.seg-social.pt):
ssd app --env prod
```

### Install with Go

```bash
go install github.com/opengovpt/ss/ssd@latest
```

### Connect an AI / MCP client

While `ssd app` is running, connect any stdio MCP client using:

```bash
ssd mcp
```

Offline validation MCP tools (`ss_validate_niss`, `ss_validate_remuneracoes`, `ss_code_tables`) work locally without a session; read-only PSi MCP tools query Segurança Social directly when connected; every mutating or certificate-issuing tool (`ss_prepare_*`, including `ss_prepare_situacao_contributiva`) only creates a validated in-memory preview. Confirm, cancel, and clear endpoints are never exposed over MCP.

## Headless server mode

Prefer `--token-file`, `--approver-token-file`, `--password-file`, and `--bearer-token-file` (`0600` files) on shared Unix systems so secrets are not placed in environment variables (visible via `/proc/<pid>/environ`):

```bash
ssd serve --env quality --addr 127.0.0.1:8080 \
  --token-file /run/secrets/ssd-token \
  --approver-token-file /run/secrets/ssd-approver \
  --password-file /run/secrets/ss-password
```

Environment variables (`SSD_TOKEN`, `SSD_APPROVER_TOKEN`, `SS_NISS`, `SS_PASSWORD`, `SS_BEARER_TOKEN`) remain supported as a fallback and are unset immediately after startup.

## License

Apache License 2.0 — see [LICENSE](LICENSE).

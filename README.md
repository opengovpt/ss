# ss

Zero-dependency Go library (`github.com/opengovpt/ss`) and local human-in-the-loop server (`ssd`) for Portugal's **Segurança Social Direta PSi** REST APIs:

- **EEAOC — Simplificação do Ciclo Contributivo** (Decreto-Lei n.º 127/2025, obrigatório a partir de **1 de janeiro de 2027**): avisos, valores apurados anuais/mensais/por trabalhador, alertas, envio de remunerações v2 (`EEAO-O158`), e confirmação mensal da obrigação contributiva (`EEAO-O173`).
- **CI — Conta Corrente e Pagamentos**: lista de valores a pagamento (`CI-O148`), consulta de documentos de pagamento com referências Multibanco/IBAN (`CI-O082`), comprovativos de pagamento (`CI-O080`), pedido de emissão (`CI-O084`), e cancelamento (`CI-O081`).
- **QLF — Vínculos e Remunerações Permanentes**: comunicação de vínculos (`QLF-O1051`), consulta e atualização de remunerações permanentes (`QLF-O1081`, `QLF-O1083`).
- **ASCD — Declaração de Situação Contributiva** (`ASCD-O113`).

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

`ssd` runs locally on `127.0.0.1`, holds your Segurança Social Direta credentials strictly in memory (never on disk, never in logs), and requires explicit human review and approval in your browser before transmitting any write (remunerations, obligation confirmation, payment document issuance/cancellation, or worker admission) to Segurança Social.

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

Every MCP read tool queries Segurança Social directly; every mutating tool (`ss_prepare_*`) only creates a validated in-memory preview. Confirm and cancel endpoints are never exposed over MCP.

## Headless server mode

```bash
export SSD_TOKEN="$(openssl rand -hex 24)"
export SSD_APPROVER_TOKEN="$(openssl rand -hex 24)"
export SS_NISS="20000073112"
export SS_PASSWORD="..."
ssd serve --env quality --addr 127.0.0.1:8080
```

## License

Apache License 2.0 — see [LICENSE](LICENSE).

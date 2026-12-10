package ss_test

import (
	"fmt"

	"github.com/opengovpt/ss"
)

func ExampleValidateNISS() {
	fmt.Println(ss.ValidateNISS("20000073112") == nil)
	fmt.Println(ss.IsEmployerNISS("20000073112"))
	fmt.Println(ss.IsWorkerNISS("11234567892"))
	fmt.Println(ss.ValidateNISS("20000073113") == nil)
	// Output:
	// true
	// true
	// true
	// false
}

func ExampleCheckRemuneracoes() {
	worker, _ := ss.ParseNISS("11234567892")
	issues := ss.CheckRemuneracoes("20000073112", []ss.ValorRemuneracaoAcerto{{
		NISSTrabalhador:     worker,
		AnoMes:              "202601",
		TipoQualificacao:    ss.QualificacaoTCO,
		NaturezaRemuneracao: "P",
		Dias:                30,
		Valor:               1515.00,
		Acerto:              ss.AcertoNao,
	}})
	fmt.Println(len(issues))
	// Output:
	// 0
}

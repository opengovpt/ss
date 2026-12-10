// Package ss provides a zero-dependency Go client and validator for the
// Portuguese Segurança Social Direta PSi REST services:
//   - EEAOC: Simplificação do Ciclo Contributivo (DL 127/2025, mandatory Jan 2027)
//   - CI: Conta Corrente e Documentos de Pagamento
//   - QLF: Vínculos e Remunerações Permanentes
//   - ASCD: Declaração de Situação Contributiva
package ss

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func invalidInput(msg string) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, msg)
}

var nissWeights = [10]int{29, 23, 19, 17, 13, 11, 7, 5, 3, 2}

// ValidateNISS validates a Portuguese 11-digit NISS (Número de Identificação
// da Segurança Social) using the official prime-weight check digit algorithm.
// Valid NISS numbers start with '1' (pessoa singular) or '2' (pessoa coletiva).
func ValidateNISS(niss string) error {
	s := strings.TrimSpace(niss)
	if len(s) != 11 {
		return invalidInput("NISS must have exactly 11 digits")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return invalidInput("NISS must contain only ASCII digits")
		}
	}
	if s[0] != '1' && s[0] != '2' {
		return invalidInput("NISS must start with 1 (individual) or 2 (entity)")
	}
	sum := 0
	for i := 0; i < 10; i++ {
		sum += int(s[i]-'0') * nissWeights[i]
	}
	expected := 9 - (sum % 10)
	actual := int(s[10] - '0')
	if actual != expected {
		return invalidInput("NISS check digit is invalid")
	}
	return nil
}

// ParseNISS validates s and parses it as an int64 suitable for PSi JSON payloads.
func ParseNISS(s string) (int64, error) {
	trimmed := strings.TrimSpace(s)
	if err := ValidateNISS(trimmed); err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: parse NISS: %v", ErrInvalidInput, err)
	}
	return n, nil
}

// FormatNISS formats an int64 NISS as an 11-digit string after validating it.
func FormatNISS(n int64) (string, error) {
	if n <= 0 {
		return "", invalidInput("NISS must be positive")
	}
	s := strconv.FormatInt(n, 10)
	if err := ValidateNISS(s); err != nil {
		return "", err
	}
	return s, nil
}

// IsEmployerNISS reports whether niss is a valid Portuguese entity NISS (prefix 2).
func IsEmployerNISS(niss string) bool {
	s := strings.TrimSpace(niss)
	return ValidateNISS(s) == nil && s[0] == '2'
}

// IsWorkerNISS reports whether niss is a valid Portuguese individual NISS (prefix 1).
func IsWorkerNISS(niss string) bool {
	s := strings.TrimSpace(niss)
	return ValidateNISS(s) == nil && s[0] == '1'
}

// ValidateYearMonth checks that ym is a 6-digit YYYYMM period (e.g. "202601").
func ValidateYearMonth(ym string) error {
	if len(ym) != 6 {
		return invalidInput("period must be in YYYYMM format")
	}
	for i := 0; i < 6; i++ {
		if ym[i] < '0' || ym[i] > '9' {
			return invalidInput("period must contain only ASCII digits (YYYYMM)")
		}
	}
	year, _ := strconv.Atoi(ym[:4])
	month, _ := strconv.Atoi(ym[4:6])
	if year < 1900 || year > 2999 || month < 1 || month > 12 {
		return invalidInput("period has an out-of-range year or month")
	}
	return nil
}

// ValidateYear checks that y is a 4-digit YYYY year (e.g. "2026").
func ValidateYear(y string) error {
	if len(y) != 4 {
		return invalidInput("year must be in YYYY format")
	}
	for i := 0; i < 4; i++ {
		if y[i] < '0' || y[i] > '9' {
			return invalidInput("year must contain only ASCII digits (YYYY)")
		}
	}
	year, _ := strconv.Atoi(y)
	if year < 1900 || year > 2999 {
		return invalidInput("year out of range")
	}
	return nil
}

// ValidateISODate checks that d is a valid calendar date in YYYY-MM-DD format.
func ValidateISODate(d string) error {
	if len(d) != 10 {
		return invalidInput("date must be in YYYY-MM-DD format")
	}
	if t, err := time.Parse("2006-01-02", d); err != nil || t.Format("2006-01-02") != d {
		return invalidInput("date is not a valid calendar date (YYYY-MM-DD)")
	}
	return nil
}

// ValidateDocumentID checks that id is 1..12 ASCII digits (CI-O081 identificador-documento / CI-O084 chave).
func ValidateDocumentID(id string) error {
	s := strings.TrimSpace(id)
	if len(s) < 1 || len(s) > 12 || !isAllASCIIUnsignedDigits(s) {
		return invalidInput("identifier must contain 1 to 12 ASCII digits")
	}
	return nil
}
